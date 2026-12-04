// For the contract tests: the scenarios in test/scenarios, run through the Spaces client, against the Go kernel the
// browser-tests harness serves on this page's origin ("browser"), or against the page's local space ("solo").
// internal/spaces/scenarios_test.go runs the same files against the kernel ("go"); where a scenario has both
// markers, the two must agree. The harness serves the files at "scenarios" beside this page, and opens a space for a
// scenario, on the kernel, at "spaces".
//
// A scenario is { about, runners, space, steps }. space: { rules: "shared-state-v1" | null, binary, participants,
// observers, config }. Members are named by short keys ("a", "b"); steps run in order, each naming its member:
//
//   { "join": "a", "name": "Kari", "role": "observer", "lane": "json" | "bin" | "mcp" }   role participant, lane json
//       by default; "mcp" is an agent through the MCP door (Go only). "rules": "x-v1" expects those rules; "invite"
//       says another invite than the link's; "refused": "full" expects the hello refused with that word.
//   { "act": "a", "action": … }                     to the rules
//   { "send": "a", "to": "all" | "leader" | 2, "channel": 3, "data": …, "times": 61 }    JSON messages
//   { "binary": "a", "to": …, "channel": 16, "data": "text" | { "size": n | "limit" | "limit+1" }, "unreliable": true,
//       "times": 200 }                             binary messages, each in a frame of its own; past the limit, sent
//                                                  past the client's own check
//   { "resync": "a" }, { "leave": "a" }            leave: space.leave, and the connection closes at once
//   { "drop": "a" }, { "resume": "a" }             the link drops, the member away until it resumes with its token
//   { "handover": "a", "to": "tv" }                a hands its own place to a new page, the member tv (handover.v1)
//   { "proof": "a" }                               a asks for a proof of itself (proof.v1), which it keeps (Go only)
//   { "app": "send", "to": …, "channel": …, "data": … }, { "app": "close" }   the app's own server, as the rules,
//                                                  over the local socket (Go only); { "app": "member", "proof": "a",
//                                                  "member": { … } | "refused": "expired" } checks a's proof
//   { "wait": 2700 }
//
// Expectations, { "expect": "a", <what>: …, "within": ms } (3 s by default), each until it holds: "state" (the latest,
// its keys in order), "members" (the latest list, each entry with the fields given), "leader" (n, or null), "ack",
// "member" (its own place, the fields given), "features" (among those turned on), "message" / "binary" / "rejected"
// (the first of those not yet expected that matches), "closed" (its connection's close code, or { code, reason },
// space.closed's reason), "open" (still connected), "time" (the space's clock answers near now), "nothing": [kinds]
// (none more of them came, within 200 ms). "@b" in an expectation is member b's id.
//
// A local space has one member, and no link to drop, hand over or be refused on.
import { spaces, SpaceError, type JoinOptions, type Json } from '../index.ts';
import { Member, wakeable } from './members.ts';
import { until, wait } from './util.ts';

interface Scenario {
  readonly name: string;
  readonly about: string;
  readonly runners: readonly string[];
  readonly space: {
    readonly rules?: string | null;
    readonly binary?: boolean;
    readonly participants?: number;
    readonly observers?: number;
    readonly config?: { readonly stateChars?: number };
  };
  readonly steps: readonly Record<string, unknown>[];
}

/** Where a scenario runs: on the Go kernel, or in the page alone. */
type Where = 'browser' | 'solo';

/** How long an expectation waits by default, as the Go runner's. */
const WITHIN_MS = 3000;
/** How long "nothing" and "open" watch by default, as the Go runner's: long enough for a stray message to come. */
const QUIET_MS = 200;
/** How far the space's clock may be from this page's, as the Go runner's: the same machine's, so a slow answer only. */
const CLOCK_MS = 5000;
/** How long a dropped member's client may take to see its link is gone: a close handshake on loopback, given time. */
const DROP_MS = 3000;

/** The scenarios, as the harness serves them. */
export async function scenarios(): Promise<Scenario[]> {
  const response = await fetch('scenarios');
  if (!response.ok) throw new Error('the harness serves no scenarios: ' + response.status);
  const files = (await response.json()) as { name: string; scenario: Omit<Scenario, 'name'> }[];
  return files.map((f) => ({ name: f.name, ...f.scenario }));
}

const text = (value: unknown): string => (typeof value === 'string' ? value : '');
const same = (a: unknown, b: unknown): boolean => JSON.stringify(a) === JSON.stringify(b);
const fits = (got: unknown, want: unknown): boolean =>
  Object.entries(want as object).every(([k, v]) => same((got as Record<string, unknown>)[k], v));
/** Takes the first item that matches from list. */
function take<T>(list: T[], match: (item: T) => boolean): boolean {
  const at = list.findIndex(match);
  if (at >= 0) list.splice(at, 1);
  return at >= 0;
}

/** The binary lane's peer byte for a destination. */
function peerByte(to: 'all' | 'leader' | 'rules' | number): number {
  if (to === 'all') return 0;
  if (to === 'leader') return 255;
  return to === 'rules' ? 254 : to;
}

export async function run(s: Scenario, where: Where): Promise<void> {
  const r = new Run(s, where),
    restore = wakeable();
  try {
    await r.open();
    for (const [i, step] of s.steps.entries()) {
      try {
        await r.step(step);
      } catch (error) {
        const member = r.members.get(text(step.expect));
        const detail = member ? '\n' + member.describe() : '';
        throw new Error('step ' + (i + 1) + ': ' + JSON.stringify(step) + ': ' + (error as Error).message + detail);
      }
    }
  } finally {
    for (const member of r.members.values()) await member.space?.leave();
    restore();
  }
}

class Run {
  readonly members = new Map<string, Member>();
  #link = '';
  #invite = '';

  readonly s: Scenario;
  readonly where: Where;

  constructor(s: Scenario, where: Where) {
    this.s = s;
    this.where = where;
  }

  /** The scenario's space, opened on the kernel by the harness, as the owner's page would open it. */
  async open(): Promise<void> {
    if (this.where === 'solo') return;
    const space = this.s.space;
    const body = {
      rules: space.rules ?? null,
      listener: 'main',
      ...(space.binary ? { binary: true } : {}),
      ...(space.config ? { config: space.config } : {}),
      ...(space.participants || space.observers
        ? {
            members: {
              ...(space.participants ? { participants: space.participants } : {}),
              observers: space.observers ?? 0,
            },
          }
        : {}),
    };
    const response = await fetch('spaces', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify(body),
    });
    const opened = (await response.json()) as { link?: string; error?: string };
    if (!response.ok || !opened.link) throw new Error('the space did not open: ' + JSON.stringify(opened));
    this.#link = opened.link;
    this.#invite = new URLSearchParams(opened.link.slice(opened.link.indexOf('#') + 1)).get('skalet.invite') ?? '';
  }

  member(key: unknown): Member {
    const member = this.members.get(text(key));
    if (!member) throw new Error('no member ' + JSON.stringify(key) + ' joined');
    return member;
  }

  async step(step: Record<string, unknown>): Promise<void> {
    if ('expect' in step) return this.expect(this.member(step.expect), step);
    if ('join' in step) return this.join(step);
    if ('act' in step) return this.member(step.act).joined.act(step.action);
    if ('send' in step) {
      const space = this.member(step.send).joined;
      for (let i = 0; i < Math.max(1, Number(step.times ?? 1)); i++)
        space.send(step.to as never, Number(step.channel), step.data);
      return;
    }
    if ('binary' in step) return this.binary(this.member(step.binary), step);
    if ('resync' in step) {
      await this.member(step.resync).joined.resync();
      return;
    }
    if ('leave' in step) return this.member(step.leave).joined.leave();
    if ('handover' in step) return this.handover(this.member(step.handover), text(step.to));
    if ('drop' in step) return this.drop(this.member(step.drop));
    if ('resume' in step) return this.member(step.resume).resume();
    if ('wait' in step) return wait(Number(step.wait));
    throw new Error('a step this runner does not take ("app" and "proof" steps are the Go runner’s)');
  }

  /** A member's own place, handed to a new page, the member key: the same member, on the same lane. */
  async handover(from: Member, key: string): Promise<void> {
    const { link } = await from.joined.handover();
    const member = new Member(key);
    member.attach(await spaces.join({ link, binary: from.joined.binary !== undefined, WebSocket: member.WebSocket }));
    this.members.set(key, member);
  }

  async join(step: Record<string, unknown>): Promise<void> {
    if (step.lane === 'mcp') throw new Error('an agent through the MCP door is the Go runner’s: mark it "go" only');
    const key = text(step.join),
      member = new Member(key),
      space = this.s.space;
    let options: JoinOptions;
    if (this.where === 'solo') {
      if (this.members.size || 'role' in step || 'invite' in step || 'rules' in step || 'refused' in step)
        throw new Error('a local space has one member, the participant who opened it, and refuses nobody');
      options = {
        name: text(step.name),
        rules: (space.rules ?? null) as 'shared-state-v1' | null,
        ...(space.config?.stateChars ? { stateChars: space.config.stateChars } : {}),
      };
    } else {
      options = {
        link: step.invite ? this.#link.replace(this.#invite, text(step.invite)) : this.#link,
        name: text(step.name),
        role: step.role === 'observer' ? 'observer' : 'participant',
        binary: step.lane === 'bin',
        WebSocket: member.WebSocket,
        ...(step.rules ? { expect: { rules: text(step.rules) } } : {}),
      };
    }
    try {
      member.attach(await spaces.join(options));
    } catch (error) {
      if (step.refused && error instanceof SpaceError && error.code === step.refused) return;
      throw error;
    }
    if (step.refused) throw new Error('joined, where Skalet should refuse it as ' + text(step.refused));
    this.members.set(key, member);
  }

  binary(member: Member, step: Record<string, unknown>): void {
    const lane = member.joined.binary;
    if (!lane) throw new Error(member.key + ' has no binary lane');
    const size = this.size(member, step.data),
      bytes = size === null ? new TextEncoder().encode(text(step.data)) : new Uint8Array(size).fill(120);
    const to = step.to as 'all' | 'leader' | 'rules' | number,
      channel = Number(step.channel);
    if (size !== null && size > member.joined.limits.binaryBytes) {
      // Past the client's own check, which refuses it: straight onto the member's socket, as another client might.
      if (!member.socket) throw new Error(member.key + ' has no socket to send past the limit on');
      let lenflags = bytes.length * 2;
      const head = [0, channel, peerByte(to)];
      for (; lenflags >= 128; lenflags = Math.floor(lenflags / 128)) head.push((lenflags % 128) | 128);
      head.push(lenflags);
      const frame = new Uint8Array(head.length + bytes.length);
      frame.set(head);
      frame.set(bytes, head.length);
      member.socket.send(frame);
      return;
    }
    for (let i = 0; i < Math.max(1, Number(step.times ?? 1)); i++) {
      if (step.unreliable) lane.stream(to, channel, bytes);
      else lane.send(to, channel, bytes);
      lane.flush(); // each its own frame
    }
  }

  /** {"size": n | "limit" | "limit+1"}: a payload's size; null for text. */
  size(member: Member, data: unknown): number | null {
    const size = (data as { size?: unknown } | null)?.size;
    if (size === undefined) return null;
    const limit = member.joined.limits.binaryBytes;
    if (size === 'limit') return limit;
    return size === 'limit+1' ? limit + 1 : Number(size);
  }

  async drop(member: Member): Promise<void> {
    member.drop();
    await until(() => member.joined.status === 'reconnecting', DROP_MS, member.key + ' to lose its link');
  }

  /** "@b" where an expectation says it: member b's id. */
  placeholders(value: unknown): Json {
    let out = JSON.stringify(value);
    for (const [key, member] of this.members)
      out = out.replaceAll(JSON.stringify('@' + key), JSON.stringify(member.space?.member.id ?? ''));
    return JSON.parse(out) as Json;
  }

  async expect(m: Member, step: Record<string, unknown>): Promise<void> {
    const within = Number(step.within ?? WITHIN_MS);
    const holds = (check: () => boolean): Promise<void> =>
      until(check, within, 'the expectation, within ' + within + ' ms');
    if ('state' in step) {
      const want = this.placeholders(step.state);
      return holds(() => m.state !== undefined && same(m.state, want));
    }
    if ('members' in step) {
      const want = this.placeholders(step.members) as Json[];
      return holds(() => m.members.length === want.length && want.every((w, i) => fits(m.members[i], w)));
    }
    if ('leader' in step) return holds(() => m.leader === step.leader);
    if ('ack' in step) return holds(() => m.ack === step.ack);
    if ('member' in step) {
      const want = this.placeholders(step.member);
      return holds(() => fits(m.joined.member, want));
    }
    if ('features' in step) return holds(() => (step.features as string[]).every((f) => m.joined.features.includes(f)));
    if ('message' in step) {
      const want = this.placeholders(step.message);
      return holds(() => take(m.messages, (heard) => fits(heard, want)));
    }
    if ('rejected' in step) return holds(() => take(m.rejected, (r) => fits(r, step.rejected)));
    if ('binary' in step) {
      const want = step.binary as { from: unknown; channel: number; data: unknown; reliable?: boolean };
      const size = this.size(m, want.data),
        data = text(want.data);
      return holds(() =>
        take(
          m.binaries,
          (b) =>
            b.from === want.from &&
            b.channel === want.channel &&
            (want.reliable === undefined || b.reliable === want.reliable) &&
            (size === null ? new TextDecoder().decode(b.bytes) === data : b.bytes.length === size),
        ),
      );
    }
    if ('closed' in step) {
      const closed = typeof step.closed === 'number' ? { code: step.closed } : (step.closed as { code: number });
      const reason = (closed as { reason?: string }).reason;
      return holds(() => m.closes.includes(closed.code) && (reason === undefined || m.ended === reason));
    }
    if ('open' in step) {
      await wait(QUIET_MS);
      const up = m.joined.status === 'connected' && (m.socket === null || m.socket.readyState === WebSocket.OPEN);
      if (!up) throw new Error(m.key + ' is not connected');
      return;
    }
    if ('time' in step) {
      const { time } = await m.joined.time();
      if (Math.abs(time - Date.now()) > CLOCK_MS) throw new Error('the space’s clock is ' + time + ', not near now');
      return;
    }
    if ('nothing' in step) {
      await wait(Number(step.within ?? QUIET_MS));
      const left = { message: m.messages.length, binary: m.binaries.length, rejected: m.rejected.length };
      for (const kind of step.nothing as (keyof typeof left)[]) {
        if (left[kind]) throw new Error(m.key + ' got ' + left[kind] + ' unexpected ' + kind);
      }
      return;
    }
    throw new Error('an expectation this runner does not know');
  }
}

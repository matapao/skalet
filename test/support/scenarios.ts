// For the contract tests: the scenarios in test/scenarios, read and run through the Spaces SDK, against a real
// Skalet ("sdk") or the SDK's local space ("solo"). test/scenarios.test.ts describes the format; the Go runner
// (internal/spaces/scenarios_test.go) runs the same files against the kernel.
import { readdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { SpaceError, spaces, type JoinOptions, type Json, type OpenOptions } from '../../web/spaces/index.ts';
import { Member } from './members.ts';

export interface Scenario {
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

const folder = path.resolve(import.meta.dirname, '..', 'scenarios');

export function scenarios(): Scenario[] {
  return readdirSync(folder)
    .filter((file) => file.endsWith('.json'))
    .sort()
    .map((file) => ({
      name: file.slice(0, -5),
      ...(JSON.parse(readFileSync(path.join(folder, file), 'utf8')) as Omit<Scenario, 'name'>),
    }));
}

const sleep = (ms: number): Promise<void> => new Promise((done) => setTimeout(done, ms));
const text = (value: unknown): string => (typeof value === 'string' ? value : '');

/** The binary lane's peer byte for a destination. */
function peerByte(to: 'all' | 'leader' | 'rules' | number): number {
  if (to === 'all') return 0;
  if (to === 'leader') return 255;
  return to === 'rules' ? 254 : to;
}

/** Where a scenario runs: a real Skalet's owner front, or the page itself (solo). */
export type Where = { readonly front: string } | 'solo';

export async function run(s: Scenario, where: Where): Promise<void> {
  const r = new Run(s, where);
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

  async open(): Promise<void> {
    if (this.where === 'solo') return;
    const space = this.s.space;
    const o: OpenOptions = {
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
    const opened = await spaces.open(o);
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
    if ('wait' in step) return sleep(Number(step.wait));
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
    if (step.lane === 'mcp')
      throw new Error('an agent through the MCP door is the Go runner’s: mark the scenario "go" only');
    const key = text(step.join),
      member = new Member(key),
      space = this.s.space;
    const options: JoinOptions =
      this.where === 'solo'
        ? {
            link: 'http://solo.test/',
            name: text(step.name),
            rules: (space.rules ?? null) as 'shared-state-v1' | null,
            ...(space.config?.stateChars ? { stateChars: space.config.stateChars } : {}),
          }
        : {
            link: step.invite ? this.#link.replace(this.#invite, text(step.invite)) : this.#link,
            name: text(step.name),
            role: step.role === 'observer' ? 'observer' : 'participant',
            binary: step.lane === 'bin',
            WebSocket: member.WebSocket,
            ...(step.rules ? { expect: { rules: text(step.rules) } } : {}),
          };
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
      // Past the SDK's own check, which refuses it: straight onto the member's socket, as another client might.
      const peer = peerByte(to);
      let lenflags = bytes.length * 2;
      const head = [0, channel, peer];
      for (; lenflags >= 128; lenflags = Math.floor(lenflags / 128)) head.push((lenflags % 128) | 128);
      head.push(lenflags);
      const frame = new Uint8Array(head.length + bytes.length);
      frame.set(head);
      frame.set(bytes, head.length);
      member.socket?.send(frame);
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
    await until(() => member.joined.status === 'reconnecting', 3000);
  }

  /** "@b" where an expectation says it: member b's id. */
  placeholders(value: unknown): Json {
    let out = JSON.stringify(value);
    for (const [key, member] of this.members)
      out = out.replaceAll(JSON.stringify('@' + key), JSON.stringify(member.space?.member.id ?? ''));
    return JSON.parse(out) as Json;
  }

  async expect(m: Member, step: Record<string, unknown>): Promise<void> {
    const within = Number(step.within ?? 3000);
    const same = (a: unknown, b: unknown): boolean => JSON.stringify(a) === JSON.stringify(b);
    const fits = (got: unknown, want: unknown): boolean =>
      Object.entries(want as object).every(([k, v]) => same((got as Record<string, unknown>)[k], v));
    const take = <T>(list: T[], match: (item: T) => boolean): boolean => {
      const at = list.findIndex(match);
      if (at >= 0) list.splice(at, 1);
      return at >= 0;
    };
    if ('state' in step) {
      const want = this.placeholders(step.state);
      return until(() => m.state !== undefined && same(m.state, want), within);
    }
    if ('members' in step) {
      const want = this.placeholders(step.members) as Json[];
      return until(() => m.members.length === want.length && want.every((w, i) => fits(m.members[i], w)), within);
    }
    if ('leader' in step) return until(() => m.leader === step.leader, within);
    if ('ack' in step) return until(() => m.ack === step.ack, within);
    if ('member' in step) {
      const want = this.placeholders(step.member);
      return until(() => fits(m.joined.member, want), within);
    }
    if ('features' in step)
      return until(() => (step.features as string[]).every((f) => m.joined.features.includes(f)), within);
    if ('message' in step) {
      const want = this.placeholders(step.message);
      return until(() => take(m.messages, (heard) => fits(heard, want)), within);
    }
    if ('rejected' in step) return until(() => take(m.rejected, (r) => fits(r, step.rejected)), within);
    if ('binary' in step) {
      const want = step.binary as { from: unknown; channel: number; data: unknown; reliable?: boolean };
      const size = this.size(m, want.data),
        data = text(want.data);
      return until(
        () =>
          take(
            m.binaries,
            (b) =>
              b.from === want.from &&
              b.channel === want.channel &&
              (want.reliable === undefined || b.reliable === want.reliable) &&
              (size === null ? new TextDecoder().decode(b.bytes) === data : b.bytes.length === size),
          ),
        within,
      );
    }
    if ('closed' in step) {
      const code = typeof step.closed === 'number' ? step.closed : (step.closed as { code: number }).code;
      return until(() => m.closes.includes(code), within);
    }
    if ('open' in step) {
      await sleep(200);
      if (m.joined.status !== 'connected' || m.closes.length) throw new Error(m.key + ' is not connected');
      return;
    }
    if ('time' in step) {
      const { time } = await m.joined.time();
      if (Math.abs(time - Date.now()) > 5000) throw new Error('the space’s clock is ' + time + ', not near now');
      return;
    }
    if ('nothing' in step) {
      await sleep(Number(step.within ?? 200));
      const left = { message: m.messages.length, binary: m.binaries.length, rejected: m.rejected.length };
      for (const kind of step.nothing as (keyof typeof left)[]) {
        if (left[kind]) throw new Error(m.key + ' got ' + left[kind] + ' unexpected ' + kind);
      }
      return;
    }
    throw new Error('an expectation this runner does not know');
  }
}

async function until(check: () => boolean, ms: number): Promise<void> {
  const deadline = performance.now() + ms;
  while (!check()) {
    if (performance.now() > deadline) throw new Error('not within ' + ms + ' ms');
    await sleep(10);
  }
}

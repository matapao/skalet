// For tests only, never bundled: one space in the test server. Its members and their grace, the leader role, JSON and
// binary routing with the sender's tag, the away member's queue, shared-state-v1 and the notifications Skalet sends,
// as internal/spaces does them (test/scenarios holds the two alike). It writes the wire itself, apart from the SDK's
// code for it, so the tests hold the SDK to the protocol.
import { SharedState, stateChars } from '../shared-state.ts';

export interface SpaceLimits {
  jsonBytes: number;
  binaryBytes: number;
  messagesPerSecond: number;
}

/** One member's connection, as its space sees it. */
export interface Link {
  readonly features: ReadonlySet<string>;
  /** A JSON-RPC message, after the binary messages already waiting for this connection. */
  text(json: string): void;
  /** One binary message; false when it was dropped (unreliable, behind a backlog). */
  message(channel: number, from: number, payload: Uint8Array, unreliable: boolean): boolean;
  close(code: number, reason: string): void;
}

type Waiting = { readonly channel: number; readonly from: number; readonly payload: Uint8Array };

export interface Held {
  readonly id: string;
  readonly n: number;
  readonly name: string;
  readonly role: 'participant' | 'observer';
  readonly kind: 'person';
  readonly resume: string;
  link: Link | null;
  away: boolean;
  ack: number;
  queue: Waiting[];
  queued: number;
  grace?: ReturnType<typeof setTimeout>;
  leading?: ReturnType<typeof setTimeout>;
}

export interface SpaceOptions {
  readonly id: string;
  readonly invite: string;
  readonly rules: string | null;
  readonly config?: unknown;
  readonly participants: number;
  readonly observers: number;
  readonly binary: boolean;
  readonly graceMs: number;
  readonly leaderGraceMs: number;
  readonly limits: SpaceLimits;
  readonly code?: string;
}

/** What queues for an away member, in bytes, before it leaves instead; and the highest member number. */
const QUEUE = 262_144,
  MAX_N = 253;

const json = (method: string, params: unknown): string => JSON.stringify({ jsonrpc: '2.0', method, params });

export class TestSpace {
  readonly members = new Map<string, Held>();
  readonly tickets = new Map<string, { name: string; role: 'participant' | 'observer'; expires: number }>();
  leader = 0;
  tick = 0;
  closed = false;
  /** Unreliable binary messages dropped for away members. */
  dropped = 0;
  readonly shared: SharedState | null;

  readonly o: SpaceOptions;

  constructor(o: SpaceOptions) {
    this.o = o;
    const config = o.config as { stateChars?: unknown } | undefined;
    this.shared = o.rules === 'shared-state-v1' ? new SharedState(stateChars(config?.stateChars)) : null;
  }

  count(role: 'participant' | 'observer'): number {
    return [...this.members.values()].filter((m) => m.role === role).length;
  }

  /** A new member, or null when its role is full. */
  add(name: string, role: 'participant' | 'observer', resume: string): Held | null {
    if (this.count(role) >= (role === 'participant' ? this.o.participants : this.o.observers)) return null;
    const taken = new Set([...this.members.values()].map((m) => m.n));
    let n = 1;
    while (taken.has(n)) n++;
    if (n > MAX_N) return null;
    const id = crypto.randomUUID();
    const m: Held = {
      id,
      n,
      name,
      role,
      kind: 'person',
      resume,
      link: null,
      away: false,
      ack: 0,
      queue: [],
      queued: 0,
    };
    this.members.set(m.id, m);
    if (role === 'participant') this.shared?.join(m.id);
    return m;
  }

  byN(n: number): Held | undefined {
    for (const m of this.members.values()) if (m.n === n) return m;
    return undefined;
  }

  list(): unknown[] {
    return [...this.members.values()].map((m) => ({
      id: m.id,
      n: m.n,
      name: m.name,
      role: m.role,
      kind: m.kind,
      connected: m.link !== null,
      away: m.away,
    }));
  }

  /** A member's connection is up: a new member, or one back within its grace. The first participant leads. */
  connected(m: Held, link: Link): void {
    clearTimeout(m.grace);
    clearTimeout(m.leading);
    m.link = link;
    m.away = false;
    if (!this.leader && m.role === 'participant') this.leader = m.n;
  }

  /** After the hello's result: the full state, then what waited for it. */
  greet(m: Held): void {
    const link = m.link;
    if (!link) return;
    link.text(json('space.state', { tick: this.tick, ack: m.ack, members: this.list(), state: this.state() }));
    const queue = m.queue;
    m.queue = [];
    m.queued = 0;
    for (const w of queue) link.message(w.channel, w.from, w.payload, false);
  }

  state(): unknown {
    return this.shared ? this.shared.snapshot() : null;
  }

  /** A member's connection dropped: it is held for the grace, and an away leader keeps the role for a while. */
  away(m: Held): void {
    if (this.closed || this.members.get(m.id) !== m) return;
    m.link = null;
    m.away = true;
    m.grace = setTimeout(() => this.leave(m), this.o.graceMs);
    this.announce();
    if (this.leader === m.n) {
      m.leading = setTimeout(() => {
        if (!m.away || this.leader !== m.n || this.members.get(m.id) !== m) return;
        const next = this.elect(m);
        if (next) this.lead(next);
      }, this.o.leaderGraceMs);
    }
  }

  /** A member leaves for good. */
  leave(m: Held): void {
    if (this.members.get(m.id) !== m) return;
    clearTimeout(m.grace);
    clearTimeout(m.leading);
    this.members.delete(m.id);
    m.link = null;
    if (m.role === 'participant') this.shared?.leave(m.id);
    this.announce();
    if (this.leader === m.n) this.lead(this.elect(m));
  }

  /** Among the participants but going: a connected one, then the lowest number; 0 when none is left. */
  elect(going: Held): number {
    let best: Held | undefined;
    for (const m of this.members.values()) {
      if (m === going || m.role !== 'participant') continue;
      if (!best || (best.away && !m.away) || (best.away === m.away && m.n < best.n)) best = m;
    }
    return best?.n ?? 0;
  }

  /** A new leader, or 0 for none, as Skalet says it. */
  lead(n: number): void {
    if (n === this.leader) return;
    this.leader = n;
    this.everyone(json('space.leader', { leader: n }), 'leader.v1');
  }

  /** space.members to every connected member. */
  announce(except?: Held): void {
    const text = json('space.members', { members: this.list() });
    for (const m of this.members.values()) if (m !== except) m.link?.text(text);
  }

  everyone(text: string, feature?: string): void {
    for (const m of this.members.values()) if (!feature || m.link?.features.has(feature)) m.link?.text(text);
  }

  /**
   * An action, checked as Skalet does: the role, then the rules, then the seq. ack moves to an action the rules took
   * or refused; a refused value is followed by the state as it stands.
   */
  act(m: Held, seq: number, action: unknown): void {
    const reject = (code: string, message: string): void =>
      m.link?.text(json('space.rejected', { seq, code, message }));
    if (m.role !== 'participant') return reject('forbidden', "An observer doesn't act.");
    if (!this.shared) return reject('forbidden', 'This space has no rules to act on.');
    if (seq <= m.ack) return reject('stale-action', 'This action was already received.');
    m.ack = seq;
    const why = this.shared.act(m.id, action);
    if (!why) return;
    reject('invalid-action', why);
    m.link?.text(json('space.state', { tick: this.tick, ack: m.ack, members: this.list(), state: this.state() }));
  }

  /** shared-state-v1 publishes on the next tick: a full state to each member, with its own ack. */
  publish(): void {
    if (!this.shared?.tick()) return;
    this.tick++;
    const members = this.list(),
      state = this.state();
    for (const m of this.members.values()) {
      m.link?.text(json('space.state', { tick: this.tick, ack: m.ack, members, state }));
    }
  }

  /** Who a destination names: everyone but the sender, the leader, or one member, the sender too. */
  targets(from: Held, to: 'all' | 'leader' | number): Held[] {
    if (to === 'all') return [...this.members.values()].filter((m) => m !== from);
    const m = this.byN(to === 'leader' ? this.leader : to);
    return m ? [m] : [];
  }

  /** A JSON message: an away member misses it, as Skalet keeps only reliable binary messages for its return. */
  sendJson(from: Held, to: 'all' | 'leader' | number, channel: number, data: unknown): void {
    const text = json('space.message', { from: from.n, channel, data });
    for (const m of this.targets(from, to)) m.link?.text(text);
  }

  /** A binary message: peer 0 everyone else, 255 the leader, 254 the rules (none here), or a member's n. */
  route(from: Held, peer: number, channel: number, payload: Uint8Array, unreliable: boolean): void {
    if (peer === 254) return;
    let to: 'all' | 'leader' | number = peer;
    if (peer === 0) to = 'all';
    else if (peer === 255) to = 'leader';
    for (const m of this.targets(from, to)) {
      if (m.link) m.link.message(channel, from.n, payload, unreliable);
      else if (unreliable) this.dropped++;
      else this.wait(m, { channel, from: from.n, payload: payload.slice() }, payload.length);
    }
  }

  /** Waits for an away member; past the queue's bound, the member leaves instead. */
  wait(m: Held, w: Waiting, size: number): void {
    if (!m.away) return;
    m.queue.push(w);
    m.queued += size;
    if (m.queued > QUEUE) this.leave(m);
  }

  /** Ends every timer, telling nobody: Skalet is stopping. */
  dispose(): void {
    this.closed = true;
    for (const m of this.members.values()) {
      clearTimeout(m.grace);
      clearTimeout(m.leading);
    }
  }

  /** The space closes: every connected member hears why. */
  close(reason: string, message: string): void {
    if (this.closed) return;
    this.closed = true;
    for (const m of this.members.values()) {
      clearTimeout(m.grace);
      clearTimeout(m.leading);
      m.link?.text(json('space.closed', { reason, message }));
      m.link?.close(4002, 'closed');
    }
    this.members.clear();
  }
}

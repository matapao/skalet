/**
 * A member's connection to a space, for apps with netcode of their own and for sync(). connect() joins the space the
 * page's address names (spaces.join with binary: true), or rides one the page joined, and gives a connection over the
 * Spaces client's binary lane: members joining, leaving, away and back come from its members list, the leader from
 * its leader event, and the shared clock from space.time. The Spaces client reconnects and resumes by itself.
 */
import { spaces, SpaceError, type JoinOptions, type Member, type Role, type Space } from '../spaces/index.ts';
import type { ConnectOptions, Connection, Lane, Stats } from './connection.ts';
import { clock, env } from './env.ts';
import { RULES } from './protocol.ts';
import { Sender } from './sender.ts';

export function connect(options: ConnectOptions = {}): Connection {
  return new Net(options);
}

const messageOf = (error: unknown): string =>
  error instanceof Error ? error.message : 'the space could not be joined';

const JOIN = ['link', 'name', 'role', 'features', 'expect', 'via', 'WebSocket'] as const;

/** What spaces.join() gets: the connection's options for it, and always the binary lane. */
function joinOptions(o: ConnectOptions): JoinOptions {
  const join: Record<string, unknown> = { binary: true };
  for (const key of JOIN) if (o[key] !== undefined) join[key] = o[key];
  return join;
}

class Net extends Sender implements Connection {
  name = '';
  role: Role = 'participant';
  readonly peers = new Map<number, string>();
  lane: Lane = 'none';
  closed = false;
  rtt = 0;
  jitter = 0;
  space: Space | null = null;

  /** The other members, by number. */
  readonly #members = new Map<number, Member>();
  /** Whether this connection joined its space itself, and so leaves it when it can't use it. */
  readonly #ours: boolean;
  #off: (() => void)[] = [];
  /** The space's clock minus this one: the wall clock until the first sample. */
  #offset = Date.now() - clock();
  #offsetSet = false;
  readonly #samples: number[] = [];
  #ping: unknown = null;

  constructor(o: ConnectOptions) {
    super(o.loopback ?? false, o.autoFlush ?? true);
    const space = o.space;
    this.#ours = !space;
    const joining = space ? Promise.resolve(space) : spaces.join(joinOptions(o));
    joining.then(
      (s) => this.#attach(s),
      (error: unknown) => this.#final(error instanceof SpaceError ? error.code : 'error', messageOf(error)),
    );
  }

  get stats(): Readonly<Stats> {
    const s = this.bin?.stats;
    return {
      framesIn: s?.framesIn ?? 0,
      framesOut: s?.framesOut ?? 0,
      bytesIn: s?.bytesIn ?? 0,
      bytesOut: s?.bytesOut ?? 0,
      dropped: (s?.dropped ?? 0) + this.dropped,
    };
  }

  isLeader(): boolean {
    return this.id !== 0 && this.id === this.leaderId;
  }

  now(): number {
    return clock() + this.#offset;
  }

  member(id: number): Member | undefined {
    const space = this.space;
    if (space && id === this.id) return { ...space.member, connected: this.connected, away: !this.connected };
    return this.#members.get(id);
  }

  close(): void {
    if (this.closed) return;
    this.flush();
    const space = this.space;
    this.#final('left', 'This member left.');
    void space?.leave();
  }

  #attach(space: Space): void {
    if (this.closed) {
      if (this.#ours) void space.leave();
      return;
    }
    if (space.status === 'disconnected') {
      this.#final('closed', 'This space has ended.');
      return;
    }
    const bin = space.binary;
    if (!bin || !space.features.includes('leader.v1')) {
      if (this.#ours) void space.leave();
      this.#final('unavailable', 'This space has no binary lane, or no leader.');
      return;
    }
    this.space = space;
    this.id = space.member.n;
    this.name = space.member.name;
    this.role = space.member.role;
    this.leaderId = space.leader ?? 0;
    this.maxMsg = space.limits.binaryBytes;
    this.connected = space.status === 'connected';
    for (const m of space.members) {
      if (m.n === this.id) continue;
      this.#members.set(m.n, m);
      this.peers.set(m.n, m.name);
    }
    this.#off = [
      space.on('members', (list) => this.#onMembers(list)),
      space.on('leader', (n) => {
        this.leaderId = n ?? 0; // 0: no leader now
        this.emit('leader', this.leaderId);
      }),
      space.on('status', (status) => {
        if (status === 'reconnecting') this.#down();
        else if (status === 'connected') this.#up();
      }),
      space.on('closed', (c) => this.#final(c.reason, c.message)),
      bin.on('message', (from, channel, bytes, reliable) => {
        let peer: number;
        if (from === 'rules') peer = RULES;
        else if (from === 'skalet') peer = 0;
        else peer = from;
        this.dispatch(peer, channel, bytes, 0, bytes.length, reliable);
      }),
    ];
    this.bin = bin;
    if (this.connected) {
      this.#setLane('ws');
      this.#startPing();
    }
    this.emit('open', { id: this.id, leaderId: this.leaderId, peers: this.peers });
    this.flush();
  }

  /** The Spaces client's members list: who joined, who left, who went away and who came back since the last one. */
  #onMembers(list: readonly Member[]): void {
    const next = new Map<number, Member>();
    for (const m of list) if (m.n !== this.id) next.set(m.n, m);
    for (const [n, m] of this.#members) {
      if (next.get(n)?.id === m.id) continue;
      this.#members.delete(n);
      this.peers.delete(n);
      this.emit('leave', n);
    }
    for (const [n, m] of next) {
      const was = this.#members.get(n);
      this.#members.set(n, m);
      if (!was) {
        this.peers.set(n, m.name);
        this.emit('peer', n, m.name);
      } else if (was.away !== m.away) this.emit(m.away ? 'away' : 'back', n);
    }
  }

  #down(): void {
    if (!this.connected) return;
    this.connected = false;
    env.clearTimeout(this.#ping);
    this.#setLane('none');
    this.emit('disconnect');
  }

  #up(): void {
    if (this.connected || this.closed) return;
    this.connected = true;
    this.#setLane('ws');
    this.#startPing();
    this.emit('resume');
    this.flush();
  }

  /* ---- the clock: quick samples first, then one a second ---- */

  #startPing(): void {
    env.clearTimeout(this.#ping);
    let n = 0;
    const tick = (): void => {
      const space = this.space;
      if (!this.connected || this.closed || !space) return;
      space.time().then(
        (t) => this.#sample(t.time, t.rtt),
        () => {},
      );
      this.#ping = env.setTimeout(tick, ++n < 6 ? 100 : 1000);
    };
    tick();
  }

  // NTP-style: of the last 8 samples, trust the one with the lowest round trip (least queueing), and slew small
  // corrections so time never jumps.
  #sample(time: number, rtt: number): void {
    if (!(rtt >= 0 && rtt <= 10000) || this.closed) return;
    this.rtt = this.rtt ? this.rtt + (rtt - this.rtt) * 0.125 : rtt;
    this.jitter += (Math.abs(rtt - this.rtt) - this.jitter) * 0.125;
    const s = this.#samples;
    s.push(rtt, time - clock());
    if (s.length > 16) s.splice(0, 2);
    let best = 0;
    for (let i = 2; i < s.length; i += 2) if (s[i]! < s[best]!) best = i;
    const target = s[best + 1]!;
    if (!this.#offsetSet || Math.abs(target - this.#offset) > 25) {
      this.#offset = target;
      this.#offsetSet = true;
    } else this.#offset += (target - this.#offset) * 0.1;
  }

  #setLane(lane: Lane): void {
    if (this.lane === lane) return;
    this.lane = lane;
    this.emit('lane', lane);
  }

  #final(reason: string, message: string): void {
    if (this.closed) return;
    this.closed = true;
    this.connected = false;
    env.clearTimeout(this.#ping);
    this.#setLane('none');
    for (const off of this.#off) off();
    this.#off = [];
    this.bin = null;
    this.emit('close', reason, message);
  }
}

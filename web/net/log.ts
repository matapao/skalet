/**
 * actions and events: an ordered log the leader keeps. A member sends its action to the leader, the leader checks it
 * (validate), numbers it and sends it to everyone, and every member applies it in that order (apply), the leader too.
 * Members joining and leaving are entries as well; observers are never members of the log, and their actions are
 * never taken. A newcomer asks for the state and gets it in chunks, with the number of the last entry in it, and
 * applies the entries after that one. events: the leader also runs the app (simulate), and what its app changes, it
 * changes through actions too.
 *
 *   ACT     member to leader   varint n (the member's own count), action
 *   LOG     leader to all      varint seq, u8 kind (0 action, 1 join, 2 leave), u8 member, [varint n, action]
 *   REJECT  leader to member   varint n: the member's actions up to n are settled
 *   WANT    member to leader   send me the state
 *   CHUNK   leader to member   pack { s: seq, m: members, l: [member, n] pairs, w: state, b: 1 when the state is bytes }
 */
import { Reader, Writer } from './codec.ts';
import { T, type Ctx, type Mode } from './hooks.ts';
import { pack } from './pack.ts';
import { ALL, LEADER } from './protocol.ts';
import { Assembler, sendChunks } from './transfer.ts';

interface Envelope {
  s: number;
  m: number[];
  l: [number, number][];
  w: Uint8Array;
  b: number;
}

const isEnvelope = (e: Partial<Envelope> | null): e is Envelope =>
  !!e && typeof e.s === 'number' && Array.isArray(e.m) && Array.isArray(e.l) && e.w instanceof Uint8Array;

export class Log implements Mode {
  #seq = 0;
  #members = new Set<number>([1]);
  /** Each member's newest action in the log, by its own count. */
  #done = new Map<number, number>();
  #pending: [number, unknown][] = [];
  #n = 0;
  #loaded = true;
  #early: Uint8Array[] = [];
  readonly #queue: [number, number, unknown][] = [];
  #busy = false;
  #leading = true;
  #leaderId = 0;
  #transfers = 0;
  readonly #asm = new Assembler();
  readonly #w = new Writer(256);
  readonly #rd = new Reader();
  readonly #c: Ctx;
  readonly #sim: boolean;

  constructor(c: Ctx, sim: boolean) {
    this.#c = c;
    this.#sim = sim;
    if (sim) c.app.simulate?.(true);
  }

  act(a: unknown): void {
    const n = ++this.#n,
      net = this.#c.net;
    if (this.#leading || !net) {
      this.#take(this.#c.me, n, a);
      return;
    }
    this.#pending.push([n, a]);
    this.#ask(net, n, a);
  }

  online(prev: number): void {
    const { me, leader } = this.#c,
      plays = this.#c.plays(me);
    if (prev !== me) {
      // The member this screen had alone takes its number; a follower's is replaced by the leader's state.
      if (leader) {
        this.#entry(2, prev, 0, null);
        if (plays) this.#entry(1, me, 0, null);
      } else {
        this.#apply(2, prev, 0, null);
        if (plays) this.#apply(1, me, 0, null);
      }
    }
    if (!leader) {
      this.#loaded = false;
      this.#early = [];
    }
    this.#leaderId = -1;
    this.role();
  }

  role(): void {
    const { net, leader, me, app } = this.#c,
      h = net ? net.leaderId : 0;
    if (h === this.#leaderId && leader === this.#leading) return;
    this.#leaderId = h;
    this.#leading = leader;
    this.#asm.release(); // a state under way came from the leader before
    if (leader) {
      // A newcomer that never got the state carries on with its own.
      this.#loaded = true;
      this.#early = [];
      if (!this.#members.has(me) && this.#c.plays(me)) this.#entry(1, me, 0, null);
      const here = new Set([me, ...this.#c.others()]);
      for (const id of this.#members) if (!here.has(id)) this.#entry(2, id, 0, null);
      const mine = this.#pending;
      this.#pending = [];
      for (const [n, a] of mine) this.#take(me, n, a);
    } else if (net) {
      if (!this.#loaded) net.send(LEADER, T.WANT);
      else for (const [n, a] of this.#pending) this.#ask(net, n, a);
    }
    if (this.#sim) app.simulate?.(leader);
  }

  peer(): void {}

  leave(id: number): void {
    if (this.#leading && this.#members.has(id)) this.#entry(2, id, 0, null);
  }

  message(from: number, type: number, r: Reader): void {
    const net = this.#c.net;
    if (this.#leading) {
      if (type === T.ACT) {
        const n = r.varint(),
          a = this.#c.codec.action.read(r);
        if (!r.overrun) this.#take(from, n, a);
      } else if (type === T.WANT) this.#give(from);
      return;
    }
    if (!net || from !== net.leaderId) return;
    if (type === T.LOG) {
      if (this.#loaded) this.#log(r);
      else this.#early.push(r.rest().slice());
    } else if (type === T.REJECT) this.#settle(r.varint());
    else if (type === T.CHUNK && !this.#loaded) this.#load(r);
  }

  frame(): void {}

  offline(): void {
    const { app, me } = this.#c;
    this.#leading = true;
    this.#leaderId = 0;
    this.#loaded = true;
    this.#asm.release();
    this.#early = [];
    for (const id of this.#members) {
      if (id === me) continue;
      this.#members.delete(id);
      app.leave?.(id);
    }
    if (this.#c.plays(me)) this.#members.add(me);
    const mine = this.#pending;
    this.#pending = [];
    for (const [n, a] of mine) this.#take(me, n, a);
    if (this.#sim) app.simulate?.(true);
  }

  #ask(net: NonNullable<Ctx['net']>, n: number, a: unknown): void {
    const w = net.begin().varint(n);
    this.#c.codec.action.write(w, a);
    net.send(LEADER, T.ACT, w);
  }

  /** On the leading member: checks an action and logs it. One at a time, so an action that apply() starts waits its turn. */
  #take(from: number, n: number, a: unknown): void {
    this.#queue.push([from, n, a]);
    if (this.#busy) return;
    this.#busy = true;
    try {
      for (let next = this.#queue.shift(); next; next = this.#queue.shift()) {
        const [member, k, x] = next,
          { app, net } = this.#c;
        if (k <= (this.#done.get(member) ?? 0)) continue;
        if (this.#members.has(member) && (!app.validate || app.validate(member, x))) this.#entry(0, member, k, x);
        else if (net && member !== this.#c.me) net.send(member, T.REJECT, net.begin().varint(k));
      }
    } finally {
      this.#busy = false;
    }
  }

  /** On the leading member: the next entry, sent to everyone and applied here as they will read it. */
  #entry(kind: number, member: number, n: number, a: unknown): void {
    const w = this.#w.reset().varint(++this.#seq).u8(kind).u8(member);
    let x = a;
    if (kind === 0) {
      const at = w.varint(n).pos;
      this.#c.codec.action.write(w, a);
      x = this.#c.codec.action.read(this.#rd.set(w.buf, at, w.pos));
    }
    this.#c.net?.send(ALL, T.LOG, w);
    this.#apply(kind, member, n, x);
  }

  #log(r: Reader): void {
    const seq = r.varint(),
      kind = r.u8(),
      member = r.u8();
    const n = kind === 0 ? r.varint() : 0,
      a = kind === 0 ? this.#c.codec.action.read(r) : null;
    if (r.overrun || seq <= this.#seq) return;
    this.#seq = seq;
    this.#apply(kind, member, n, a);
  }

  #apply(kind: number, member: number, n: number, a: unknown): void {
    const app = this.#c.app;
    if (kind === 0) {
      this.#done.set(member, n);
      if (member === this.#c.me) this.#settle(n);
      app.apply?.(member, a);
    } else if (kind === 1) {
      this.#members.add(member);
      app.join?.(member);
    } else {
      this.#members.delete(member);
      this.#done.delete(member);
      app.leave?.(member);
    }
  }

  #settle(n: number): void {
    while (this.#pending.length && this.#pending[0]![0] <= n) this.#pending.shift();
  }

  /** On the leading member: a newcomer asks for the state. One that takes part joins first, so the state has it. */
  #give(member: number): void {
    const { app, net, codec } = this.#c;
    if (!net) return;
    if (!this.#members.has(member) && this.#c.plays(member)) this.#entry(1, member, 0, null);
    const state = app.snapshot?.(),
      raw = state instanceof Uint8Array,
      body = new Writer(1024);
    if (!raw) codec.state.write(body, state);
    const w = new Writer(body.pos + 256);
    pack.write(w, {
      s: this.#seq,
      m: [...this.#members],
      l: [...this.#done],
      w: raw ? state : body.view(),
      b: raw ? 1 : 0,
    });
    sendChunks(net, T.CHUNK, member, ++this.#transfers, w.view());
  }

  #load(r: Reader): void {
    const whole = this.#asm.add(r);
    if (!whole) return;
    const e = pack.read(new Reader(whole)) as Partial<Envelope> | null;
    if (!isEnvelope(e)) return;
    this.#seq = e.s;
    this.#members = new Set(e.m);
    this.#done = new Map(e.l);
    this.#loaded = true;
    this.#c.app.restore?.(e.b ? e.w : this.#c.codec.state.read(new Reader(e.w)));
    const early = this.#early;
    this.#early = [];
    for (const bytes of early) this.#log(new Reader(bytes));
  }
}

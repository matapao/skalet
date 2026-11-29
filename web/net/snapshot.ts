/**
 * snapshot and predict: the leader steps the app and sends each member what changed, entity by entity, since the last
 * state that member confirmed (and everything when it has confirmed none, or every so often). The others send their
 * input and draw the leader's states a little in the past. predict also moves this screen's own member at once, and
 * replays the inputs the leader hasn't applied yet on top of each state it sends. The leader applies each member's
 * inputs one a tick, two while more than DEPTH wait; with none waiting, the member keeps its last input. Observers
 * get the states and send only their confirmations.
 *
 *   STATE  leader to member   u8 flags (1 changes since a base, 2 inputs applied), u16 seq, [u16 base], f64 time,
 *                             [u16 last input applied], varint n, n x (str key, bytes entity), varint m, m x str key gone
 *   INPUT  member to leader   u8 flags (1 ack), [u16 newest state in], u16 first input's seq, u8 n, n inputs
 */
import { Reader, Writer } from './codec.ts';
import { T, type Ctx, type Mode } from './hooks.ts';
import { Interp, type Sample } from './interp.ts';
import { LEADER, seqNewer } from './protocol.ts';
import { Ticks } from './ticks.ts';

/** States kept on both sides, and how far back a confirmed state may be to send changes against it. */
const RING = 64,
  WINDOW = 32;
/** predict: the newest inputs each message repeats, in case one is lost. */
const REPEAT = 6;
/**
 * predict: ms of its inputs a member keeps until the leader has applied them. More than an away leader keeps its
 * role (2.5 s), so this screen's own member moves on until then.
 */
const KEEP_MS = 4000;
/** On the leader, a member's inputs waiting: above DEPTH two go a tick, and past BURST all but the newest DEPTH are skipped. */
const DEPTH = 2,
  BURST = 8;

interface Ent {
  readonly b: Uint8Array;
  readonly v: unknown;
}
type World = Map<string, Ent>;

/** The leader's view of one member. */
class Follower {
  ack = -1;
  full = -Infinity;
  last = -1;
  applied = -1;
  readonly sent: (World | undefined)[] = [];
  readonly seqs = new Int32Array(RING).fill(-1);
  readonly queue: [number, unknown][] = [];
}

const values = (w: World): Map<string, unknown> => new Map([...w].map(([k, e]) => [k, e.v]));

function same(a: Uint8Array, w: Writer): boolean {
  if (a.length !== w.pos) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== w.buf[i]) return false;
  return true;
}

export class Snapshots implements Mode {
  readonly #stepping: boolean;
  readonly #t: Ticks;
  readonly #every: number;
  readonly #per: number;
  readonly #keep: number;
  #since = 0;
  #ticks = 0;
  /** The leader this screen follows (its own number when it leads), and whether it leads. */
  #leaderId = 0;
  #leading = true;
  // Leading: the states sent, and each member's.
  #seq = 0;
  #last: World = new Map();
  readonly #followers = new Map<number, Follower>();
  // Following: the states in, and this screen's inputs.
  readonly #ring: (World | undefined)[] = [];
  readonly #rseq = new Int32Array(RING).fill(-1);
  #newest = -1;
  #world: World | null = null;
  #fresh = false;
  readonly #past = new Interp<World>(RING);
  #inSeq = 0;
  #pending: { q: number; v: unknown; b: Uint8Array }[] = [];
  /** predict: this screen's own member after its last two ticks (a, b), on the newest state seq, up to input q. */
  #mine: { seq: number; q: number; a: unknown; b: unknown } | null = null;
  /** Members who left the space, whose entities a state from before may still hold. */
  readonly #left = new Set<number>();
  readonly #w = new Writer(1024);
  readonly #rd = new Reader();
  readonly #c: Ctx;
  readonly #predicts: boolean;

  constructor(c: Ctx, predicting: boolean) {
    this.#c = c;
    this.#predicts = predicting;
    this.#stepping = predicting || !!c.app.step;
    this.#t = new Ticks(c.o.tick ?? (predicting ? 60 : 30));
    this.#every = 1000 / (c.o.rate ?? 20);
    this.#per = Math.max(1, Math.round(this.#every / this.#t.ms));
    this.#keep = Math.ceil(KEEP_MS / this.#t.ms);
    c.app.simulate?.(true);
  }

  /** predict, for a screen whose member takes part: an observer only watches. */
  get #predicting(): boolean {
    return this.#predicts && this.#c.plays(this.#c.me);
  }

  online(prev: number): void {
    // The member this screen had alone takes its number; a follower's is replaced by the leader's state.
    const { app, me } = this.#c;
    if (prev !== me) {
      app.leave?.(prev);
      if (this.#c.plays(me)) app.join?.(me);
    }
    this.#leaderId = -1;
    this.role();
  }

  role(): void {
    const { app, net, leader } = this.#c,
      h = net ? net.leaderId : 0;
    if (h === this.#leaderId && leader === this.#leading) return;
    this.#leaderId = h;
    if (leader && !this.#leading) {
      // Carry on from the latest state in, with this screen's own member where it predicted it, and without the
      // members who left since.
      this.#carryOn([]);
      this.#pending = [];
      this.#followers.clear();
      this.#last = new Map();
      for (const id of this.#c.others()) if (this.#c.plays(id)) app.join?.(id);
    }
    if (!leader) {
      // Another leader numbers its states afresh: what came before is no base for them.
      this.#ring.length = 0;
      this.#rseq.fill(-1);
      this.#newest = -1;
      this.#world = null;
      this.#past.clear();
    }
    this.#mine = null;
    this.#leading = leader;
    app.simulate?.(leader);
  }

  peer(id: number): void {
    this.#left.delete(id);
    if (this.#leading && this.#c.plays(id)) this.#c.app.join?.(id);
  }

  leave(id: number): void {
    this.#left.add(id);
    this.#followers.delete(id);
    if (this.#c.plays(id)) this.#c.app.leave?.(id);
  }

  message(from: number, type: number, r: Reader): void {
    const net = this.#c.net;
    if (type === T.STATE && !this.#leading && net && from === net.leaderId) this.#receive(r);
    else if (type === T.INPUT && this.#leading) this.#input(from, r);
  }

  frame(_now: number, dt: number): void {
    const t = this.#t;
    if (this.#stepping || !this.#leading) {
      t.add(dt);
      while (t.due) {
        t.take();
        this.#tick();
      }
    }
    if (!this.#leading) this.#draw(t.alpha);
    else if (this.#stepping) this.#c.app.draw?.(t.alpha);
    else if ((this.#since += dt) >= this.#every) {
      this.#since = Math.min(this.#since - this.#every, this.#every);
      this.#send();
    }
  }

  offline(gone: number[]): void {
    const app = this.#c.app;
    if (!this.#leading) this.#carryOn(gone);
    else for (const id of gone) app.leave?.(id);
    this.#pending = [];
    this.#mine = null;
    this.#followers.clear();
    this.#leaderId = 0;
    this.#leading = true;
    app.simulate?.(true);
  }

  #tick(): void {
    const { app, net, me } = this.#c;
    if (this.#leading) {
      for (const [id, s] of this.#followers) {
        // Inputs that pile up (at the start, or in a burst after a stall) go two a tick, or are skipped, so the
        // member's lag doesn't stay. With none waiting, its entity keeps the last input it had.
        const q = s.queue;
        if (q.length > BURST) q.splice(0, q.length - DEPTH);
        for (let n = q.length > DEPTH ? 2 : 1; n > 0 && q.length; n--) {
          const [seq, v] = q.shift()!;
          s.applied = seq;
          app.control?.(id, v);
        }
      }
      if (app.input && this.#c.plays(me)) app.control?.(me, app.input());
      app.step?.(this.#t.ms / 1000);
      if (net && ++this.#ticks >= this.#per) {
        this.#ticks = 0;
        this.#send();
      }
      return;
    }
    if (!net) return;
    const q = (this.#inSeq = (this.#inSeq + 1) & 0xffff),
      codec = this.#c.codec.input,
      plays = this.#c.plays(me);
    const m = net.begin().u8(this.#newest >= 0 ? 1 : 0);
    if (this.#newest >= 0) m.u16(this.#newest);
    if (this.#predicting) {
      codec.write(this.#w.reset(), app.input ? app.input() : null);
      this.#pending.push({ q, v: codec.read(this.#rd.set(this.#w.view())), b: this.#w.view().slice() });
      if (this.#pending.length > this.#keep) this.#pending.shift();
      const from = Math.max(0, this.#pending.length - REPEAT);
      m.u16(this.#pending[from]!.q).u8(this.#pending.length - from);
      for (let i = from; i < this.#pending.length; i++) m.raw(this.#pending[i]!.b);
    } else {
      const input = plays && app.input !== undefined;
      m.u16(q).u8(input ? 1 : 0);
      if (input) codec.write(m, app.input?.());
    }
    net.stream(LEADER, T.INPUT, m);
  }

  #send(): void {
    const { app, net } = this.#c;
    // Alone in the space there is nobody to send to.
    if (!net || !app.snapshot || !this.#c.others().length) return;
    const raw = (app.snapshot() ?? {}) as Record<string, unknown>,
      cur: World = new Map(),
      w = this.#w,
      codec = this.#c.codec.state;
    for (const k of Object.keys(raw)) {
      const v = raw[k];
      if (v === undefined) continue;
      codec.write(w.reset(), v);
      const was = this.#last.get(k);
      cur.set(k, was && same(was.b, w) ? was : { b: w.view().slice(), v });
    }
    this.#last = cur;
    const seq = (this.#seq = (this.#seq + 1) & 0xffff),
      now = net.now(),
      at = seq % RING,
      full = this.#c.o.full ?? 10000;
    for (const id of this.#c.others()) {
      let s = this.#followers.get(id);
      if (!s) this.#followers.set(id, (s = new Follower()));
      let view = cur;
      if (app.interest) {
        view = new Map();
        for (const [k, e] of cur) if (app.interest(id, k, e.v)) view.set(k, e);
      }
      const a = s.ack,
        ok = a >= 0 && s.seqs[a % RING] === a && ((seq - a) & 0xffff) < WINDOW && now - s.full < full;
      const base = ok ? s.sent[a % RING] : undefined;
      if (!base) s.full = now;
      s.sent[at] = view;
      s.seqs[at] = seq;
      const applied = this.#predicts && s.applied >= 0;
      const m = net
        .begin()
        .u8((base ? 1 : 0) | (applied ? 2 : 0))
        .u16(seq);
      if (base) m.u16(a);
      m.f64(now);
      if (applied) m.u16(s.applied);
      let n = 0;
      for (const [k, e] of view) if (base?.get(k) !== e) n++;
      m.varint(n);
      for (const [k, e] of view) if (base?.get(k) !== e) m.str(k).bytes(e.b);
      const gone = base ? [...base.keys()].filter((k) => !view.has(k)) : [];
      m.varint(gone.length);
      for (const k of gone) m.str(k);
      net.stream(id, T.STATE, m);
    }
  }

  #receive(r: Reader): void {
    const f = r.u8(),
      seq = r.u16(),
      b = f & 1 ? r.u16() : -1,
      t = r.f64(),
      applied = f & 2 ? r.u16() : -1;
    if (this.#newest >= 0 && !seqNewer(seq, this.#newest)) return;
    const base = b >= 0 ? this.#ring[b % RING] : undefined;
    if (b >= 0 && (!base || this.#rseq[b % RING] !== b)) return;
    const world: World = new Map(base),
      codec = this.#c.codec.state;
    for (let n = r.varint(); n > 0 && !r.overrun; n--) {
      const k = r.str(),
        bytes = r.bytes().slice();
      world.set(k, { b: bytes, v: codec.read(this.#rd.set(bytes)) });
    }
    for (let n = r.varint(); n > 0 && !r.overrun; n--) world.delete(r.str());
    if (r.overrun) return;
    this.#ring[seq % RING] = world;
    this.#rseq[seq % RING] = seq;
    this.#newest = seq;
    this.#world = world;
    this.#fresh = true;
    this.#past.push(t, world);
    while (applied >= 0 && this.#pending.length && !seqNewer(this.#pending[0]!.q, applied)) this.#pending.shift();
  }

  #input(from: number, r: Reader): void {
    let s = this.#followers.get(from);
    if (!s) this.#followers.set(from, (s = new Follower()));
    if (r.u8() & 1) {
      const a = r.u16();
      if (s.ack < 0 || seqNewer(a, s.ack)) s.ack = a;
    }
    // An observer's confirmations count; its input never does.
    if (!this.#c.plays(from)) return;
    let q = r.u16();
    const codec = this.#c.codec.input;
    for (let n = r.u8(); n > 0; n--, q = (q + 1) & 0xffff) {
      const v = codec.read(r);
      if (r.overrun) return;
      if (s.last >= 0 && !seqNewer(q, s.last)) continue;
      s.last = q;
      if (this.#stepping) s.queue.push([q, v]);
      else this.#c.app.control?.(from, v);
    }
  }

  /**
   * Restores the newest state in, with this screen's own member where it predicted it, then takes out the members
   * who aren't in the space any more.
   */
  #carryOn(gone: number[]): void {
    if (!this.#world) return;
    const app = this.#c.app,
      view = values(this.#world),
      m = this.#mine?.seq === this.#newest ? this.#mine : null;
    if (this.#predicting && m) view.set(this.#key(), m.b);
    app.restore?.(Object.fromEntries(view));
    if (this.#predicting && !m) for (const p of this.#pending) app.predict?.(p.v, this.#t.ms / 1000);
    for (const id of new Set([...this.#left, ...gone])) app.leave?.(id);
  }

  /** Each frame while following: the others in the past (blended when the app can), this screen's own member now. */
  #draw(alpha: number): void {
    const { app, net } = this.#c;
    if (!net || !this.#world || !app.restore) return;
    if (!app.blend && !this.#predicting) {
      if (this.#fresh) app.restore(Object.fromEntries(values(this.#world)));
      this.#fresh = false;
      return;
    }
    const at = app.blend
      ? this.#past.sample(net.now() - (this.#c.o.smooth ?? 1.5 * this.#every + 2 * net.jitter))
      : null;
    const view = at ? this.#blend(at) : values(this.#world);
    if (this.#predicting) this.#own(view, alpha);
    else app.restore(Object.fromEntries(view));
  }

  #blend(at: Sample<World>): Map<string, unknown> {
    const out = new Map<string, unknown>(),
      app = this.#c.app;
    for (const [k, e] of at.b) {
      const a = at.a.get(k);
      out.set(k, a && a !== e && at.t < 1 && app.blend ? app.blend(a.v, e.v, at.t, k) : e.v);
    }
    return out;
  }

  #key(): string {
    const { app, me } = this.#c;
    return app.member ? app.member(me) : 'p' + me;
  }

  /**
   * predict: restores view with this screen's own member as the newest state has it and the inputs the leader hasn't
   * applied yet played on top, drawn between its last two ticks (blend, at alpha). Each input is played once on a
   * state: until the next state comes, a new tick plays on from where the last one left the member.
   */
  #own(view: Map<string, unknown>, alpha: number): void {
    const app = this.#c.app,
      k = this.#key(),
      leader = this.#world?.get(k),
      p = this.#pending,
      dt = this.#t.ms / 1000;
    const show = (own: unknown): void => {
      if (own !== undefined) view.set(k, own);
      app.restore?.(Object.fromEntries(view));
    };
    if (!leader || !app.snapshot) {
      show(leader?.v);
      for (const x of p) app.predict?.(x.v, dt);
      return;
    }
    const m = this.#mine?.seq === this.#newest ? this.#mine : null;
    const from = m ? p.findIndex((x) => m.q < 0 || seqNewer(x.q, m.q)) : 0;
    let a = m ? m.a : leader.v,
      b = m ? m.b : leader.v;
    if (from >= 0 && from < p.length) {
      show(b);
      for (let i = from; i < p.length; i++) {
        if (i === p.length - 1) a = i > from ? this.#copy(k) : b;
        app.predict?.(p[i]!.v, dt);
      }
      b = this.#copy(k);
      // A snapshot without this screen's member: it stays as played.
      if (a === undefined || b === undefined) {
        this.#mine = null;
        return;
      }
    }
    this.#mine = { seq: this.#newest, q: p.at(-1)?.q ?? -1, a, b };
    show(app.blend && a !== b ? app.blend(a, b, alpha, k) : b);
  }

  /** The app's entity k as it is now, through the state's codec, as a state would bring it. */
  #copy(k: string): unknown {
    const v = (this.#c.app.snapshot?.() as Record<string, unknown> | null | undefined)?.[k],
      codec = this.#c.codec.state;
    if (v === undefined) return undefined;
    codec.write(this.#w.reset(), v);
    return codec.read(this.#rd.set(this.#w.view()));
  }
}

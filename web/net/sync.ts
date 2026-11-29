/**
 * sync(): makes an app shared through its hooks. The app starts alone at once; when the page's address names a space
 * (or a space or join options are given), sync() joins it, and once in it runs a mode against the hooks: the leader
 * runs the app, the others follow it, and a new leader carries on from the last state it has. When the space can't
 * be joined in time, refuses this screen or ends, the app carries on alone. A page that goes away (pagehide) leaves.
 *
 *   const { sync } = await import('/.skalet/net.js');
 *   sync(globalThis.appHooks, { mode: 'predict' });
 */
import { channels, type Channels } from './channels.ts';
import { connect } from './client.ts';
import type { Connection } from './connection.ts';
import { Emitter } from './emitter.ts';
import { clock, env, report } from './env.ts';
import { CHANNELS, type Ctx, type Hooks, type Mode, type ModeName } from './hooks.ts';
import type { Session, SessionEvents, SyncOptions } from './hooks.ts';
import { Lockstep } from './lockstep.ts';
import { Log } from './log.ts';
import { netParams, netsim, troubled, type SimSocket } from './netsim.ts';
import { overlay } from './overlay.ts';
import { json, pack, pack32 } from './pack.ts';
import { RULES } from './protocol.ts';
import { Snapshots } from './snapshot.ts';

const MODES: readonly ModeName[] = ['snapshot', 'predict', 'actions', 'events', 'lockstep'];

export function sync(hooks: Hooks, options: SyncOptions = {}): Session {
  return new Sync(hooks, options);
}

/**
 * Calls fn every animation frame with the frame's own time, and every 100 ms in a hidden page, which gets none. The
 * frame's time, not the moment its callback runs: frames at an even rate then get their ticks evenly.
 */
function loop(fn: (now: number) => void): () => void {
  const raf = env.requestAnimationFrame;
  let on = true,
    gen = 0,
    timer: unknown = null;
  const run =
    (g: number) =>
    (time?: number): void => {
      if (!on || g !== gen) return;
      gen++;
      env.clearTimeout(timer);
      try {
        fn(typeof time === 'number' ? time : clock());
      } catch (error) {
        report(error);
      }
      next();
    };
  const next = (): void => {
    raf?.(run(gen));
    timer = env.setTimeout(run(gen), raf ? 100 : 16);
  };
  next();
  return () => {
    on = false;
    env.clearTimeout(timer);
  };
}

/** Whether an address names a space. */
const namesSpace = (href: string): boolean => /[#&]skalet\.space=/.test(href);

class Sync extends Emitter<SessionEvents> implements Session, Ctx {
  readonly mode: ModeName;
  readonly codec: Ctx['codec'];
  readonly ready: Promise<boolean>;
  net: Connection | null = null;
  id = 1;
  leader = true;
  #settle: (online: boolean) => void = () => {};
  readonly #m: Mode;
  #ch: Channels | null = null;
  #seated = false;
  /** Who takes part, of the members seen: kept past a member's leave, for the modes to handle it. */
  readonly #plays = new Map<number, boolean>();
  #timer: unknown = null;
  #hide: (() => void) | null = null;
  #unhook: (() => void) | null = null;
  readonly #end: () => void;
  #last = clock();

  readonly app: Hooks;
  readonly o: SyncOptions;

  constructor(app: Hooks, o: SyncOptions) {
    super();
    this.app = app;
    this.o = o;
    this.mode = o.mode ?? 'snapshot';
    if (!MODES.includes(this.mode)) throw new RangeError('@skalet/net: sync() modes are ' + MODES.join(', '));
    const base = o.json ? json : pack,
      drawn = o.f32 && !o.json && (this.mode === 'snapshot' || this.mode === 'predict') ? pack32 : base;
    this.codec = { state: o.codecs?.state ?? drawn, input: o.codecs?.input ?? drawn, action: o.codecs?.action ?? base };
    this.ready = new Promise((resolve) => {
      this.#settle = resolve;
    });
    app.me?.(1);
    if (this.mode === 'lockstep') this.#m = new Lockstep(this);
    else if (this.mode === 'actions' || this.mode === 'events') this.#m = new Log(this, this.mode === 'events');
    else this.#m = new Snapshots(this, this.mode === 'predict');
    this.#end = loop((now) => {
      // A timer's frame in a hidden page can run after the next frame began.
      const dt = Math.min(Math.max(now - this.#last, 0), 1000);
      this.#last = Math.max(this.#last, now);
      this.#m.frame(now, dt);
    });
    this.#join();
  }

  get me(): number {
    return this.id;
  }

  isLeader(): boolean {
    return this.leader;
  }

  others(): number[] {
    const net = this.net;
    if (!net) return [];
    return [...net.peers.keys()].filter((id) => id !== RULES && id !== net.id).sort((a, b) => a - b);
  }

  plays(id: number): boolean {
    const net = this.net;
    if (!net || !this.#seated) return true; // alone, everyone takes part
    const member = net.member(id);
    if (member) return member.role === 'participant' && member.kind === 'person';
    return this.#plays.get(id) ?? false;
  }

  drift(member: number, tick: number): void {
    this.emit('drift', member, tick);
  }

  act(action: unknown): void {
    if (!this.#m.act) throw new RangeError('@skalet/net: act() is for the actions and events modes');
    if (!this.plays(this.id)) return; // an observer watches
    this.#m.act(action);
  }

  send(channel: string, value?: unknown, to?: number): void {
    this.#ch?.send(channel, value, to);
  }

  stream(channel: string, value?: unknown, to?: number): void {
    this.#ch?.stream(channel, value, to);
  }

  leave(): void {
    this.net?.close();
  }

  stop(): void {
    this.leave();
    this.#end();
    this.#hide?.();
  }

  #join(): void {
    const o = this.o,
      search = env.location?.search ?? '',
      given = o.space;
    const href = o.join?.link ?? env.location?.href ?? '';
    if (given ? given.local : o.join?.via !== 'parent' && !namesSpace(href)) {
      this.#settle(false);
      return;
    }
    const asked = { ...(typeof o.net === 'string' ? netParams('?net=' + o.net) : o.net), ...netParams(search) };
    let sim: SimSocket | undefined, net: Connection;
    try {
      if (!given && troubled(asked)) sim = netsim(asked, o.join?.WebSocket);
      net = this.net = connect(given ? { space: given } : { ...o.join, ...(sim ? { WebSocket: sim } : {}) });
    } catch (error) {
      report(error);
      this.#settle(false);
      return;
    }
    if (!o.keepMember) {
      // Leaves at once: in a sandboxed frame the page comes back as a new member anyway, and an away member would keep
      // its place in the app for the grace, and the leader role for 2.5 s.
      const bye = (): void => this.leave();
      env.addEventListener?.('pagehide', bye);
      this.#unhook = () => env.removeEventListener?.('pagehide', bye);
    }
    const names = o.channels ?? [];
    if (names.length) {
      const ch = (this.#ch = channels(net, names, { first: CHANNELS, codec: this.codec.action }));
      for (const name of names) ch.on(name, (value, from) => this.emit('message', name, value, from));
    }
    if (asked.stats) {
      const line = (): string =>
        this.mode + ' ' + (this.leader ? 'leader' : 'member') + ' ' + this.id + (sim ? '  lost ' + sim.lost : '');
      this.#hide = overlay(net, line);
    }
    this.#timer = env.setTimeout(() => {
      if (!this.#seated) net.close();
    }, o.timeout ?? 10000);
    const role = (): void => {
      this.leader = net.isLeader();
      this.#m.role();
    };
    net.on('open', () => {
      env.clearTimeout(this.#timer);
      if (net.space?.local) {
        net.close(); // a space in the page: this screen is alone in it
        return;
      }
      const prev = this.id;
      this.id = net.id;
      this.leader = net.isLeader();
      this.#seated = true;
      for (const id of net.peers.keys()) this.#plays.set(id, this.plays(id));
      this.app.me?.(net.id);
      this.#m.online(prev);
      this.#settle(true);
      this.emit('online', net.id, net.leaderId);
    });
    net.on('leader', () => {
      role();
      this.emit('leader', this.leader);
    });
    net.on('resume', role);
    net.on('peer', (id) => {
      this.#plays.set(id, this.plays(id));
      this.#m.peer(id);
    });
    net.on('leave', (id) => {
      this.#m.leave(id);
      this.#plays.delete(id);
    });
    net.on('away', (id) => this.emit('away', id));
    net.on('back', (id) => this.emit('back', id));
    net.on('message', (from, channel, r) => {
      if (channel < CHANNELS) this.#m.message(from, channel, r);
    });
    net.on('close', (reason, message) => {
      env.clearTimeout(this.#timer);
      const gone = this.others();
      this.net = null;
      this.#ch = null;
      this.leader = true;
      if (this.#seated) this.#m.offline(gone);
      this.#seated = false;
      this.#hide?.();
      this.#hide = null;
      this.#unhook?.();
      this.#unhook = null;
      this.#settle(false);
      this.emit('offline', reason, message);
    });
  }
}

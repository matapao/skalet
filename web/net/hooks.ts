/** What sync() takes and returns, and what its modes share: their context and their message channels. */
import type { Space } from '../spaces/index.ts';
import type { Reader } from './codec.ts';
import type { ConnectOptions, Connection } from './connection.ts';
import type { NetOptions } from './netsim.ts';
import type { Codec } from './pack.ts';

export type ModeName = 'snapshot' | 'predict' | 'actions' | 'events' | 'lockstep';

/**
 * An app's hooks: plain functions over plain data. Each mode uses some of them (see index.ts); a hook a mode doesn't
 * use is never called. Ids are member numbers, 1 to 253; alone, this screen's own is 1. Observers (and agents) watch:
 * they never join, and their input is never used.
 */
export interface Hooks {
  /** Which member this screen controls and follows. */
  me?(id: number): void;
  /**
   * Adds or removes a member. snapshot and predict: join on the leader, leave everywhere. actions, events and
   * lockstep: on every member at the same point. Once in a space, every mode also moves this screen's own member from
   * 1 to its number (leave(1), join(n)). join must ignore a member already there.
   */
  join?(id: number): void;
  leave?(id: number): void;
  /**
   * snapshot, predict and events: true where this screen runs the app (alone, or the space's leader), false where it
   * only shows what arrives (predict: and moves its own member through predict()).
   */
  simulate?(on: boolean): void;
  /**
   * The state. snapshot and predict: entities by a key that stays the same ({ p1: {…}, rock7: {…} }), each sent
   * only when it changed. actions, events and lockstep: everything a newcomer needs, sent once (events: also a
   * Uint8Array).
   */
  snapshot?(): unknown;
  /** Replaces the state with one snapshot() gave. predict: with everything predict() reads. */
  restore?(state: unknown): void;
  /**
   * snapshot and predict: one entity between two states, t from 0 to 1, for smooth drawing. predict: also this
   * screen's own member between its last two ticks, at the alpha draw() gets.
   */
  blend?(a: unknown, b: unknown, t: number, key: string): unknown;
  /** snapshot and predict: whether member gets this entity at all. Default: every member gets everything. */
  interest?(member: number, key: string, entity: unknown): boolean;
  /** snapshot, predict and lockstep: this screen's input right now, sampled each tick: read the devices here. */
  input?(): unknown;
  /** Steers member id with an input from the next step on; null means no input. */
  control?(id: number, input: unknown): void;
  /** predict and lockstep (snapshot too, when given): advances the app by one tick of dt seconds. */
  step?(dt: number): void;
  /**
   * Where sync() steps the app (alone, on the leader, every member in lockstep): each frame after its ticks. alpha,
   * 0 to 1, is how far the frame is from the last tick to the next, for drawing between the two.
   */
  draw?(alpha: number): void;
  /** predict: moves this screen's own member one tick with its own input, on top of the leader's latest state. */
  predict?(input: unknown, dt: number): void;
  /** predict: the key of member id's entity in snapshot(). Default 'p' + id. */
  member?(id: number): string;
  /** actions and events, on the leader: whether member id may do this now. Default: yes. */
  validate?(id: number, action: unknown): boolean;
  /** actions and events: does it, on every member, in the leader's order. */
  apply?(id: number, action: unknown): void;
  /** lockstep: a number that sums up the state, compared between members to find drift. */
  checksum?(): number;
}

export interface SyncOptions {
  /** Default 'snapshot'. */
  readonly mode?: ModeName;
  /** snapshot and predict: states the leader sends per second. Default 20. */
  readonly rate?: number;
  /**
   * Ticks per second: inputs sent (snapshot), the app stepped (predict, lockstep, snapshot with step). Default 30;
   * predict 60, lockstep 20.
   */
  readonly tick?: number;
  /** snapshot and predict: ms the others are drawn in the past. Default 1.5 state intervals plus twice the jitter. */
  readonly smooth?: number;
  /** snapshot and predict: ms between full states, the safety net beside the changes. Default 10000. */
  readonly full?: number;
  /** lockstep: ticks between an input and the tick it plays in. Default 2. */
  readonly delay?: number;
  /** lockstep: ticks between checksums. Default one second's worth. */
  readonly check?: number;
  /** JSON text instead of binary. */
  readonly json?: boolean;
  /** snapshot and predict: numbers that aren't whole go as 32-bit floats in states and inputs (pack32). */
  readonly f32?: boolean;
  /** Your own codecs for states (and their entities), inputs, and actions. */
  readonly codecs?: { readonly state?: Codec; readonly input?: Codec; readonly action?: Codec };
  /** The app's own message names, for session.send(), stream() and the message event. */
  readonly channels?: readonly string[];
  /** ms to wait to join the space before carrying on alone. Default 10000. */
  readonly timeout?: number;
  /**
   * true: a page that goes away keeps its member for the space's grace, as a dropped link does, for a page that can
   * resume it. By default sync() leaves the space at pagehide: a sandboxed frame comes back as a new member anyway.
   */
  readonly keepMember?: boolean;
  /** The network simulator and stats overlay, as in ?net=: 'lag:120,jitter:30,loss:5,kbps:256,stats'. ?net= adds. */
  readonly net?: string | NetOptions;
  /** What spaces.join() gets (binary is always on): the link, a name, a role, via: 'parent'. */
  readonly join?: Omit<ConnectOptions, 'space' | 'loopback' | 'autoFlush'>;
  /** A space the page joined itself, with binary: true, for sync() to ride instead. */
  readonly space?: Space;
}

export interface SessionEvents {
  /** In a space. */
  online: (id: number, leaderId: number) => void;
  /** Alone from now on: the space ended, refused this screen, or none could be joined in time. */
  offline: (reason: string, message: string) => void;
  /** The leader changed; leading is true where this screen leads now. */
  leader: (leading: boolean) => void;
  away: (id: number) => void;
  back: (id: number) => void;
  /** lockstep: member's state stopped matching the leader's at tick. Both the leader and that member hear it. */
  drift: (member: number, tick: number) => void;
  /** A message on one of the app's channels. */
  message: (channel: string, value: unknown, from: number) => void;
}

export interface Session {
  readonly mode: ModeName;
  /** The connection while in a space; null alone. */
  readonly net: Connection | null;
  /** This screen's member. */
  readonly id: number;
  /** true once in a space, false when carrying on alone. */
  readonly ready: Promise<boolean>;
  /** Whether this screen runs the app: alone, or the space's leader. */
  isLeader(): boolean;
  /**
   * actions and events: does an action. Alone or on the leader it is checked and done at once; elsewhere the leader
   * decides. An observer's goes nowhere.
   */
  act(action: unknown): void;
  /** On one of the app's channels: reliable and ordered. to: ALL (the default), LEADER or a member. */
  send(channel: string, value?: unknown, to?: number): void;
  /** Unreliable, latest wins. */
  stream(channel: string, value?: unknown, to?: number): void;
  on<K extends keyof SessionEvents>(name: K, fn: SessionEvents[K]): this;
  off<K extends keyof SessionEvents>(name: K, fn: SessionEvents[K]): this;
  /** Leaves the space for good and carries on alone. */
  leave(): void;
  /** Leaves, and stops driving the app. */
  stop(): void;
}

/** What a mode sees of its session. */
export interface Ctx {
  readonly app: Hooks;
  readonly o: SyncOptions;
  readonly net: Connection | null;
  readonly me: number;
  /** This screen leads: alone, or the space's leader. */
  readonly leader: boolean;
  readonly codec: { readonly state: Codec; readonly input: Codec; readonly action: Codec };
  /** The other members in the space, in order: observers too, who get what everyone gets. */
  others(): number[];
  /** Whether member id takes part: a participant that is a person. Observers and agents watch. */
  plays(id: number): boolean;
  drift(member: number, tick: number): void;
}

/** A mode: it starts alone in its constructor. */
export interface Mode {
  /** In a space; prev is the member this screen was until now. */
  online(prev: number): void;
  /** The leader changed, or this screen's link came back. */
  role(): void;
  peer(id: number): void;
  leave(id: number): void;
  /** One of sync()'s own messages. */
  message(from: number, type: number, r: Reader): void;
  frame(now: number, dt: number): void;
  /** The space is gone: carry on alone. gone: the other members that were in it. */
  offline(gone: number[]): void;
  act?(action: unknown): void;
}

/** sync()'s own channels; the app's start at 16. */
export const T = {
  STATE: 0,
  INPUT: 1,
  ACT: 2,
  LOG: 3,
  REJECT: 4,
  WANT: 5,
  CHUNK: 6,
  MEMBER: 7,
  CHECK: 8,
  DRIFT: 9,
} as const;
export const CHANNELS = 16;

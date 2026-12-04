/**
 * What connect() takes and returns: a connection to a space's members over the Spaces client's binary lane, with
 * its events, its sending and its clock. Members are numbers, 1 to 253; the leader runs what one member must run.
 */
import type { JoinOptions, Member, Role, Space } from '../spaces/index.ts';
import type { Payload, Reader, Writer } from './codec.ts';

export interface ConnectOptions extends Omit<JoinOptions, 'binary' | 'rules' | 'stateChars'> {
  /** A space the page joined itself, with binary: true. Default: spaces.join() with these options. */
  readonly space?: Space;
  /** Also deliver your own ALL and LEADER messages to yourself: handy when the leader also takes part. */
  readonly loopback?: boolean;
  /** false: nothing is sent until you call flush(), for example once per tick. */
  readonly autoFlush?: boolean;
}

export type Lane = 'ws' | 'none';

export interface Stats {
  framesIn: number;
  framesOut: number;
  bytesIn: number;
  bytesOut: number;
  /** stream() messages dropped because the link was down or backed up. */
  dropped: number;
}

export interface OpenInfo {
  /** This member's number. */
  readonly id: number;
  readonly leaderId: number;
  /** The other members, by number: their names. */
  readonly peers: ReadonlyMap<number, string>;
}

export interface ConnectionEvents {
  /** In the space. */
  open: (info: OpenInfo) => void;
  /** A binary message. Read r before returning: it is reused for the next message. from is 254 for the rules. */
  message: (from: number, channel: number, r: Reader, reliable: boolean) => void;
  /** Someone joined. */
  peer: (id: number, name: string) => void;
  /** Someone left for good. */
  leave: (id: number) => void;
  /** Someone's link dropped; the space holds the member while it reconnects. */
  away: (id: number) => void;
  /** Someone who was away is back. */
  back: (id: number) => void;
  /** The leader changed: its number, or 0 when the space has none (its last participant left). */
  leader: (leaderId: number) => void;
  /** The end: you left, the space closed or refused you. reason is the Spaces client's (left, closed, forbidden…). */
  close: (reason: string, message: string) => void;
  /** Your own link dropped. The Spaces client reconnects by itself; Skalet holds the member meanwhile. */
  disconnect: () => void;
  /** Your link came back. A leader should send full state now: messages in flight when it dropped may be lost. */
  resume: () => void;
  lane: (lane: Lane) => void;
}

/** What connect() returns. */
export interface Connection {
  /** This member's number; 0 until in the space. */
  readonly id: number;
  readonly name: string;
  readonly role: Role;
  readonly leaderId: number;
  /** The other members, by number: their names. */
  readonly peers: ReadonlyMap<number, string>;
  readonly connected: boolean;
  /** True once the connection has ended for good. */
  readonly closed: boolean;
  readonly lane: Lane;
  /** Smoothed round trip to Skalet, in ms, and its jitter. */
  readonly rtt: number;
  readonly jitter: number;
  /** The largest message the space takes. */
  readonly maxMsg: number;
  readonly stats: Readonly<Stats>;
  /** The Spaces client's space underneath, once in it. */
  readonly space: Space | null;
  isLeader(): boolean;
  /** The space's clock in ms: the same timeline for every member. */
  now(): number;
  /** One member, with its role and kind; undefined for one not in the space. */
  member(id: number): Member | undefined;
  /** A scratch Writer for one message, emptied each call. Pass it to send() or stream(). */
  begin(): Writer;
  /** Reliable and ordered. to: ALL, LEADER, RULES or a member. channel: 0 to 255. */
  send(to: number, channel: number, data?: Payload): void;
  /** Unreliable, latest wins: stale data is dropped, not queued. Payloads over 1000 bytes go reliably. */
  stream(to: number, channel: number, data?: Payload): void;
  /** Sends what is queued now. Automatic after each task, unless autoFlush is false. */
  flush(): void;
  /** Leaves the space for good: the others see leave at once. */
  close(): void;
  on<K extends keyof ConnectionEvents>(name: K, fn: ConnectionEvents[K]): this;
  off<K extends keyof ConnectionEvents>(name: K, fn: ConnectionEvents[K]): this;
}

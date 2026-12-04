// The Spaces client's public types: a space and its members, the events it emits, its binary lane, and what join()
// and open() take and give. A space is the same object whether it is on the network, local to the page, or bridged
// from a parent.
import type { WebSocketConstructor } from './env.ts';

/** A JSON value, as it travels. */
export type Json = null | boolean | number | string | Json[] | { [key: string]: Json };

export type Role = 'participant' | 'observer';
export type Kind = 'person' | 'agent';

/** One member, as the hello's result gives this one. */
export interface MemberInfo {
  /** A UUID, for JSON and MCP. */
  readonly id: string;
  /** 1 to 253: the member's number on the binary lane, and its address for send(). */
  readonly n: number;
  readonly name: string;
  readonly role: Role;
  readonly kind: Kind;
}

/** One member in the members list. */
export interface Member extends MemberInfo {
  /** Its connection is up now. */
  readonly connected: boolean;
  /** Its connection dropped; the space holds the member for its grace. */
  readonly away: boolean;
}

/** connecting: the first connection; reconnecting: after a lost link; disconnected: for good. */
export type Status = 'connecting' | 'connected' | 'reconnecting' | 'disconnected';

export type RejectCode = 'invalid-action' | 'stale-action' | 'forbidden' | 'unavailable';

export interface Rejection {
  readonly seq: number;
  readonly code: RejectCode;
  readonly message: string;
  /** The action, when this page still had it. */
  readonly action?: Json;
}

/**
 * Why the space ended for this member: one of space.closed's reasons (the space closed); left (leave(), or Skalet
 * closed with 1000); replaced (4001, the member connected again elsewhere); credential-expired (4003, or a resume
 * refused as expired); refused (a resume refused otherwise); lost (reconnecting failed); detached (a bridge ended).
 */
export type ClosedReason =
  | 'closed'
  | 'idle'
  | 'expired'
  | 'app-stopped'
  | 'app-updated'
  | 'left'
  | 'replaced'
  | 'credential-expired'
  | 'refused'
  | 'lost'
  | 'detached';

export interface Closed {
  readonly reason: ClosedReason;
  readonly message: string;
  /** The WebSocket close code, or 0 where there was no socket. */
  readonly code: number;
}

/** A state's tick and this member's ack; with state.delta.v1, the rules' delta (the state stays the last full one). */
export interface StateUpdate {
  readonly tick: number;
  readonly ack: number;
  readonly delta?: Json;
}

/** Where send() goes: everyone else, the leader, or one member by n. */
export type To = 'all' | 'leader' | number;
/** The binary lane can also reach the rules. */
export type BinaryTo = To | 'rules';
export type From = number | 'rules';
export type BinaryFrom = number | 'rules' | 'skalet';

export interface Limits {
  /** The largest JSON-RPC message, in UTF-8 bytes. */
  readonly jsonBytes: number;
  /** The largest binary payload. */
  readonly binaryBytes: number;
  readonly messagesPerSecond: number;
}

/** A full state, as resync() gives it. */
export interface Snapshot {
  readonly tick: number;
  readonly ack: number;
  readonly members: readonly Member[];
  readonly state: Json;
}

/** The space's clock: its time now in ms since the epoch, and the round trip it was measured over. */
export interface SpaceTime {
  readonly time: number;
  readonly rtt: number;
}

export interface SpaceEvents {
  state: (state: Json, update: StateUpdate) => void;
  members: (members: readonly Member[]) => void;
  /** The leader's n; null when the space has none (its last participant left). */
  leader: (leader: number | null) => void;
  message: (from: From, channel: number, data: Json) => void;
  rejected: (rejection: Rejection) => void;
  closed: (closed: Closed) => void;
  status: (status: Status) => void;
}

export type BinaryListener = (from: BinaryFrom, channel: number, bytes: Uint8Array, reliable: boolean) => void;

/** A binary payload: any typed array or DataView, or an ArrayBuffer. */
export type Bytes = ArrayBufferView | ArrayBuffer;

export interface BinaryStats {
  framesIn: number;
  framesOut: number;
  bytesIn: number;
  bytesOut: number;
  /** Unreliable messages this page dropped: offline, or behind a backed-up socket. */
  dropped: number;
}

/** The binary lane: what is sent during one task leaves as one frame, reliable messages first. */
export interface BinaryLane {
  /** Reliable and ordered. */
  send(to: BinaryTo, channel: number, bytes: Bytes): void;
  /** Unreliable: dropped where the link is down or backed up, never reordered. */
  stream(to: BinaryTo, channel: number, bytes: Bytes): void;
  /** Sends what is waiting now, instead of at the end of the task. */
  flush(): void;
  /** bytes stay valid after the listener returns. */
  on(event: 'message', listener: BinaryListener): () => void;
  readonly stats: Readonly<BinaryStats>;
}

export interface Space {
  /** The space's id: 12 hex digits. */
  readonly id: string;
  readonly member: MemberInfo;
  readonly members: readonly Member[];
  readonly state: Json;
  /** The leader's n; null without leader.v1, or while the space has none. */
  readonly leader: number | null;
  readonly rules: { readonly id: string | null };
  /** True for a space in the page, with no network. */
  readonly local: boolean;
  readonly status: Status;
  /** The features the hello's result turned on. */
  readonly features: readonly string[];
  readonly limits: Limits;
  /** Present when bin.v1 was negotiated, and in a local space. */
  readonly binary?: BinaryLane;
  /** Returns a function that removes the listener. */
  on<K extends keyof SpaceEvents>(event: K, listener: SpaceEvents[K]): () => void;
  /** To the rules: any JSON. Its ack comes back in a state, or it is rejected. */
  act(action: unknown): void;
  /** To the others, past the rules: channel 0 to 255, data any JSON. */
  send(to: To, channel: number, data: unknown): void;
  resync(): Promise<Snapshot>;
  time(): Promise<SpaceTime>;
  /**
   * Leaves for good. In a frame, this page's view of the space ends: the parent page keeps its place, and its bridge
   * holds what comes for the frame's next page.
   */
  leave(): Promise<void>;
  /**
   * This member's place, for another page or device (handover.v1): its link seats whoever opens it as this member, its
   * number, name and value, once, within 5 minutes, and this page's connection then ends as replaced. A new hand-over
   * replaces the one before. Only a page that holds the connection hands its place over: not a framed page, nor a
   * local space.
   */
  handover(): Promise<Handover>;
  /**
   * A one-time proof that this page is this member (proof.v1), for the app's own server, which asks Skalet whose it is
   * (space.member on the local socket). It holds for a minute. Not for a framed page or a local space.
   */
  proof(): Promise<string>;
}

/** A member's place, handed over: the link to open elsewhere, and its one-time ticket alone. */
export interface Handover {
  readonly link: string;
  readonly ticket: string;
}

/** How spaces.bridge() shares a space with a frame. */
export interface BridgeOptions {
  /** The frame left (its leave()): the parent keeps its place, and decides itself whether to leave. */
  readonly onLeave?: () => void;
}

export interface JoinOptions {
  /** The address with the space's link in its fragment. Default: the page's own. */
  readonly link?: string;
  /** For an invite: 1 to 24 characters. Default 'Guest'. */
  readonly name?: string;
  /** For an invite. Default 'participant'. */
  readonly role?: Role;
  /** Asks for the binary lane (skalet.spaces.v1.bin and bin.v1). */
  readonly binary?: boolean;
  /** More features to ask for, beside members.v1, state.v1, leader.v1, time.v1 (and bin.v1 with binary). */
  readonly features?: readonly string[];
  /** Refuses a space whose rules are other than these. */
  readonly expect?: { readonly rules: string };
  /** 'parent': the space a parent page shares with this frame through spaces.bridge(). */
  readonly via?: 'parent';
  /** A local space's rules. Default null. */
  readonly rules?: null | 'shared-state-v1';
  /** A local space's shared-state-v1 bound on each value, in UTF-16 units. Default 4096, at most 65536. */
  readonly stateChars?: number;
  /** A WebSocket class to connect with instead of the page's own, such as net.js's network simulator. */
  readonly WebSocket?: WebSocketConstructor;
}

export interface OpenOptions {
  /** The rules' id, or null for a space without rules. Default null. */
  readonly rules?: string | null;
  /** The listener the space is for: its fronts may join it. */
  readonly listener: string;
  readonly members?: { readonly participants?: number; readonly observers?: number };
  /** Also give the space a four-character code, which Skalet picks. (An app's own server may choose it instead.) */
  readonly code?: boolean;
  /** Let members use the binary lane. */
  readonly binary?: boolean;
  /** The rules' config: bounded JSON. */
  readonly config?: unknown;
  /** How long a dropped member is held. */
  readonly graceSeconds?: number;
}

export interface Opened {
  readonly space: string;
  /** The secret link to hand out. */
  readonly link: string;
  readonly code?: string;
}

/** What GET /.skalet/spaces/<id> tells a holder of an invite, ticket or resume token. */
export interface SpaceInfo {
  readonly space: string;
  readonly rules: { readonly id: string | null };
  readonly members: readonly Member[];
  /** The listener the space was opened for. */
  readonly listener?: string;
  readonly code?: string;
}

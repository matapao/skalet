// The Spaces protocol's names and numbers as the browser SDK speaks them: the socket's path and subprotocols, the
// hello's features, the binary lane's peer bytes, the close codes, Skalet's JSON-RPC errors, and the limits a client
// assumes until a hello's result gives the space's own.

/** The protocol's major version, in the hello and its result. */
export const PROTOCOL = 1;
/** On the page's own front, for the WebSocket and the HTTP calls. */
export const PATH = '/.skalet/spaces';
export const SUBPROTOCOL = { bin: 'skalet.spaces.v1.bin', json: 'skalet.spaces.v1.json' } as const;
export const CLIENT = { name: 'skalet-spaces', version: '0.1.0' } as const;

export const FEATURE = {
  members: 'members.v1',
  state: 'state.v1',
  delta: 'state.delta.v1',
  bin: 'bin.v1',
  leader: 'leader.v1',
  time: 'time.v1',
  handover: 'handover.v1',
  proof: 'proof.v1',
} as const;

/**
 * The binary lane's peer byte. To Skalet: everyone else, the leader, the rules, or a member's n. From Skalet: the
 * sender's n, the rules, or Skalet itself.
 */
export const PEER = { all: 0, skalet: 0, rules: 254, leader: 255, maxMember: 253 } as const;

/** WebSocket close codes from Skalet. */
export const CLOSE = {
  left: 1000,
  stopping: 1001,
  binaryOnJson: 1003,
  invalidJson: 1007,
  policy: 1008,
  tooBig: 1009,
  replaced: 4001,
  closed: 4002,
  expired: 4003,
} as const;

/** The JSON-RPC error codes, by the word Skalet puts in their data.code. */
export const ERROR = {
  parse: -32700,
  'invalid-request': -32600,
  'method-not-found': -32601,
  'invalid-params': -32602,
  protocol: -32010,
  expired: -32011,
  full: -32012,
  forbidden: -32013,
  closed: -32014,
  rate: -32015,
  unavailable: -32016,
  taken: -32017,
} as const;

/**
 * What a client assumes until the hello's result gives the space's own limits: Skalet's default JSON size and rate,
 * and the largest binary payload it allows.
 */
export const DEFAULT_LIMITS = { jsonBytes: 16_384, binaryBytes: 1_048_576, messagesPerSecond: 60 } as const;

/** After a lost link: 450 ms × the attempt, at most 5 s apart, at most 8 attempts. */
export const RECONNECT = { stepMs: 450, maxMs: 5000, attempts: 8 } as const;

/** A member's name: 1 to 24 characters (code points). */
export const NAME_MAX = 24;
/** The name an invite joins with when the page gives none, and a local space's member's. */
export const DEFAULT_NAME = 'Guest';

/** A space's id: 12 lowercase hex digits. */
export const SPACE_ID = /^[0-9a-f]{12}$/;

/** space.rejected's codes, and space.closed's reasons. */
export const REJECT_CODES: readonly string[] = ['invalid-action', 'stale-action', 'forbidden', 'unavailable'];
export const CLOSED_REASONS: readonly string[] = ['closed', 'idle', 'expired', 'app-stopped', 'app-updated'];

/** shared-state-v1's id, the one rules a local space can run. */
export const SHARED_STATE = 'shared-state-v1';

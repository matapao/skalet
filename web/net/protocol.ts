/**
 * The binary lane as net.js uses it (bin.v1, through the Spaces client). Every WebSocket binary message is a frame:
 *
 *   frame    = kind:u8 (0)  message+
 *   message  = channel:u8  peer:u8  lenflags:varint  payload[len]
 *   lenflags = len * 2 + (unreliable ? 1 : 0)              varint: unsigned LEB128; numbers little-endian
 *   peer     to Skalet:   0 everyone else · 255 the leader · 254 the rules · 1–253 a member
 *            from Skalet: the sender's n · 254 the rules · 0 Skalet
 *
 * What a relay would send as system messages (hello, welcome, join, leave, away, back, the leader, ping, pong, errors)
 * comes over the Spaces client's JSON-RPC lane instead: the hello, space.members, space.leader and space.time.
 */

/** Destination: every other member of the space. */
export const ALL = 0;
/** Destination: whoever leads right now. */
export const LEADER = 255;
/** Destination, and sender: the space's rules. */
export const RULES = 254;
/** The highest member number. */
export const MAX_MEMBER = 253;
/** The highest channel. sync() keeps 0 to 15. */
export const MAX_CHANNEL = 255;

export const LIMITS = {
  /** stream() payloads larger than this are sent reliably instead. */
  unreliablePayload: 1000,
  /** The largest message, until the space's limits say otherwise. */
  message: 1 << 20,
} as const;

/** a is the same as or newer than b, for 16-bit sequence numbers that wrap around. */
export function seqOk(a: number, b: number): boolean {
  return ((a - b) & 0xffff) < 0x8000;
}

/** a is newer than b, for 16-bit sequence numbers that wrap around. */
export function seqNewer(a: number, b: number): boolean {
  const d = (a - b) & 0xffff;
  return d !== 0 && d < 0x8000;
}

/**
 * Steps through the messages of a frame without allocating. After next() returns true, channel, peer, start, end
 * and unreliable describe the current message.
 */
export class Cursor {
  buf: Uint8Array = new Uint8Array(0);
  pos = 0;
  limit = 0;
  channel = 0;
  peer = 0;
  start = 0;
  end = 0;
  unreliable = false;

  reset(buf: Uint8Array, pos: number, limit: number): this {
    this.buf = buf;
    this.pos = pos;
    this.limit = limit;
    return this;
  }

  /** Moves to the next message. False at the end of the frame, or where it is cut short or malformed. */
  next(): boolean {
    const b = this.buf;
    const limit = this.limit;
    let q = this.pos;
    if (q + 3 > limit) return false;
    this.channel = b[q]!;
    this.peer = b[q + 1]!;
    q += 2;
    let lenflags = 0;
    let mul = 1;
    for (let i = 0; ; i++) {
      // Six varint bytes reach 2^42, far past any message limit.
      if (q >= limit || i === 6) return false;
      const c = b[q++]!;
      lenflags += (c & 127) * mul;
      if (c < 128) break;
      mul *= 128;
    }
    const end = q + Math.floor(lenflags / 2);
    if (end > limit) return false;
    this.start = q;
    this.end = end;
    this.unreliable = lenflags % 2 === 1;
    this.pos = end;
    return true;
  }
}

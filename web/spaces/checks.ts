// The checks every kind of space makes on what an app passes in, so a network space, a local one and a bridged one
// throw the same errors: destinations, channels, names and roles, JSON values, and byte payloads.
import { NAME_MAX, PEER } from './protocol.ts';
import type { BinaryTo, Json, Role, To } from './types.ts';

const encoder = new TextEncoder();

/** A member's n: 1 to 253. */
export function isMemberNumber(n: unknown): n is number {
  return typeof n === 'number' && Number.isInteger(n) && n >= 1 && n <= PEER.maxMember;
}

export function checkTo(to: unknown): To {
  if (to === 'all' || to === 'leader' || isMemberNumber(to)) return to;
  throw new RangeError("Spaces: send to 'all', 'leader' or a member's n (1 to 253).");
}

export function checkBinaryTo(to: unknown): BinaryTo {
  if (to === 'rules') return to;
  if (to === 'all' || to === 'leader' || isMemberNumber(to)) return to;
  throw new RangeError("Spaces: send bytes to 'all', 'leader', 'rules' or a member's n (1 to 253).");
}

/** The peer byte for a destination. */
export function peerOf(to: BinaryTo): number {
  if (to === 'all') return PEER.all;
  if (to === 'leader') return PEER.leader;
  return to === 'rules' ? PEER.rules : to;
}

export function checkChannel(channel: unknown): number {
  if (typeof channel === 'number' && Number.isInteger(channel) && channel >= 0 && channel <= 255) return channel;
  throw new RangeError('Spaces: a channel is a whole number from 0 to 255.');
}

/** A string's length in code points: a surrogate pair is one. */
function codePoints(s: string): number {
  return s.replace(/[\uD800-\uDBFF][\uDC00-\uDFFF]/g, '_').length;
}

export function checkName(name: unknown): string {
  const length = typeof name === 'string' ? codePoints(name) : 0;
  if (typeof name === 'string' && length >= 1 && length <= NAME_MAX) return name;
  throw new RangeError('Spaces: a name is 1 to ' + NAME_MAX + ' characters.');
}

export function checkRole(role: unknown): Role {
  if (role === 'participant' || role === 'observer') return role;
  throw new RangeError("Spaces: a role is 'participant' or 'observer'.");
}

/** value as compact JSON text; throws for what JSON can't carry. */
export function jsonText(value: unknown): string {
  let text: string | undefined;
  try {
    text = JSON.stringify(value);
  } catch (error) {
    throw new TypeError('Spaces: send JSON values: ' + (error instanceof Error ? error.message : 'not JSON'));
  }
  if (text === undefined) throw new TypeError('Spaces: send JSON values, not ' + typeof value + '.');
  return text;
}

/** value as JSON: a copy, the way it arrives on the other side. */
export function asJson(value: unknown): Json {
  return JSON.parse(jsonText(value)) as Json;
}

export function utf8Length(text: string): number {
  return encoder.encode(text).length;
}

/** The bytes of a payload, as a view (no copy). */
export function toBytes(bytes: unknown): Uint8Array {
  if (bytes instanceof Uint8Array) return bytes;
  if (ArrayBuffer.isView(bytes)) return new Uint8Array(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  if (bytes instanceof ArrayBuffer || Object.prototype.toString.call(bytes) === '[object ArrayBuffer]') {
    return new Uint8Array(bytes as ArrayBuffer);
  }
  throw new TypeError('Spaces: send bytes as a Uint8Array, another typed array, or an ArrayBuffer.');
}

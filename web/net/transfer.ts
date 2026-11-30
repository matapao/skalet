/**
 * A whole state for a newcomer, in reliable chunks within the space's message limit: each chunk is its transfer's
 * number, its index and the count, then its bytes. Reliable messages from one member arrive in order, so the
 * receiver only appends.
 */
import { Writer, type Reader } from './codec.ts';
import type { Connection } from './connection.ts';

const CHUNK = 60_000;

export function sendChunks(net: Connection, type: number, to: number, id: number, bytes: Uint8Array): void {
  const size = Math.max(1024, Math.min(CHUNK, net.maxMsg - 64));
  const n = Math.max(1, Math.ceil(bytes.length / size));
  for (let i = 0; i < n; i++)
    net.send(
      to,
      type,
      net
        .begin()
        .varint(id)
        .varint(i)
        .varint(n)
        .raw(bytes.subarray(i * size, (i + 1) * size)),
    );
}

/**
 * The most one whole state may come to, its chunks together: far past what a real-time app sends a newcomer, and
 * short of what would exhaust a tab. Only the leader sends one, and a leader is any member: a transfer past this is
 * dropped, not kept growing.
 */
export const TRANSFER_BYTES = 64 << 20;

export class Assembler {
  #id = -1;
  #next = 0;
  #w = new Writer(1024);
  readonly #limit: number;

  constructor(limit = TRANSFER_BYTES) {
    this.#limit = limit;
  }

  /**
   * Adds a chunk; returns the whole once its last chunk is in. A newer transfer replaces one in progress; one that can
   * no longer complete (a chunk out of order, malformed, or past the limit) is dropped with its bytes.
   */
  add(r: Reader): Uint8Array | null {
    const id = r.varint(),
      i = r.varint(),
      n = r.varint();
    if (i === 0) {
      this.release();
      this.#id = id;
    }
    if (id !== this.#id) return null;
    const bytes = r.rest();
    if (r.overrun || i !== this.#next || i >= n || this.#w.pos + bytes.length > this.#limit) {
      this.release();
      return null;
    }
    this.#w.raw(bytes);
    this.#next++;
    if (this.#next < n) return null;
    const whole = this.#w.view().slice();
    this.release();
    return whole;
  }

  /** Drops the transfer in progress and its bytes: no transfer now will complete, as when the leader changes. */
  release(): void {
    this.#id = -1;
    this.#next = 0;
    if (this.#w.buf.length > 1024) this.#w = new Writer(1024);
    else this.#w.reset();
  }
}

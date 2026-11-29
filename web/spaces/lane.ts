// The binary lane (bin.v1) on the page's side. What is sent during one task leaves as one frame, reliable messages
// first; a frame is cut between messages past 64 KiB. Unreliable messages are dropped while the link is down or the
// socket is backed up; reliable ones wait for the link to come back.
//
//   frame    = kind:u8 (0)  message+
//   message  = channel:u8  peer:u8  lenflags:varint  payload[len]
//   lenflags = len * 2 + (unreliable ? 1 : 0)                varint: unsigned LEB128
import { checkBinaryTo, checkChannel, peerOf, toBytes } from './checks.ts';
import { report } from './env.ts';
import { PEER } from './protocol.ts';
import type { BinaryFrom, BinaryLane, BinaryListener, BinaryStats, BinaryTo, Bytes } from './types.ts';

/** A frame's size past which a batch is cut between messages: one frame never holds up the next for long. */
const FRAME_BYTES = 65_536;
/** Socket backlog past which unreliable messages are dropped instead of queued: stale state is worthless. */
const HIGH_WATER = 16_384;

/** Where a lane's frames go: a socket, a loopback, a parent page. */
export interface LaneSink {
  online(): boolean;
  /** Bytes the socket has not sent yet. */
  buffered(): number;
  maxPayload(): number;
  frame(bytes: Uint8Array): void;
  /** While offline: keeps a reliable message for when the link is back; false when there is no room. */
  hold(peer: number, channel: number, bytes: Uint8Array): boolean;
}

/** A growing batch of messages. */
class Batch {
  buf = new Uint8Array(2048);
  pos = 0;
  count = 0;

  put(channel: number, peer: number, payload: Uint8Array, unreliable: boolean): void {
    const need = this.pos + payload.length + 10;
    if (need > this.buf.length) {
      let size = this.buf.length * 2;
      while (size < need) size *= 2;
      const next = new Uint8Array(size);
      next.set(this.buf.subarray(0, this.pos));
      this.buf = next;
    }
    const b = this.buf;
    let p = this.pos;
    b[p++] = channel;
    b[p++] = peer;
    let v = payload.length * 2 + (unreliable ? 1 : 0);
    while (v >= 128) {
      b[p++] = (v % 128) | 128;
      v = Math.floor(v / 128);
    }
    b[p++] = v;
    b.set(payload, p);
    this.pos = p + payload.length;
    this.count++;
  }

  reset(): void {
    this.pos = 0;
    this.count = 0;
    if (this.buf.length > FRAME_BYTES) this.buf = new Uint8Array(2048);
  }
}

export interface Message {
  readonly channel: number;
  readonly peer: number;
  readonly unreliable: boolean;
  readonly start: number;
  readonly end: number;
}

/** Each message in b from start to end; stops where the bytes are cut short or malformed. */
export function* messages(b: Uint8Array, start: number, end: number): Generator<Message> {
  let q = start;
  while (q + 3 <= end) {
    const channel = b[q]!,
      peer = b[q + 1]!;
    q += 2;
    let lenflags = 0,
      mul = 1,
      i = 0;
    for (;;) {
      // Six varint bytes reach 2^42, far past any payload limit.
      if (q >= end || i++ === 6) return;
      const c = b[q++]!;
      lenflags += (c & 127) * mul;
      if (c < 128) break;
      mul *= 128;
    }
    const stop = q + Math.floor(lenflags / 2);
    if (stop > end) return;
    yield { channel, peer, unreliable: lenflags % 2 === 1, start: q, end: stop };
    q = stop;
  }
}

/** Who a peer byte from Skalet names; null for one no sender has. */
function fromPeer(peer: number): BinaryFrom | null {
  if (peer === PEER.rules) return 'rules';
  if (peer === PEER.skalet) return 'skalet';
  return peer <= PEER.maxMember ? peer : null;
}

function frameOf(b: Uint8Array, start: number, end: number): Uint8Array {
  const f = new Uint8Array(1 + end - start);
  f.set(b.subarray(start, end), 1);
  return f;
}

export class Lane implements BinaryLane {
  readonly stats: BinaryStats = { framesIn: 0, framesOut: 0, bytesIn: 0, bytesOut: 0, dropped: 0 };
  readonly #sink: LaneSink;
  readonly #rel = new Batch();
  readonly #un = new Batch();
  #listeners: readonly BinaryListener[] = [];
  #queued = false;
  #ended = false;
  readonly #flushNow = (): void => this.flush();

  constructor(sink: LaneSink) {
    this.#sink = sink;
  }

  send(to: BinaryTo, channel: number, bytes: Bytes): void {
    this.#put(to, channel, bytes, false);
  }

  stream(to: BinaryTo, channel: number, bytes: Bytes): void {
    this.#put(to, channel, bytes, true);
  }

  on(event: 'message', listener: BinaryListener): () => void {
    if (event !== 'message') throw new RangeError("Spaces: the binary lane's one event is 'message'.");
    if (typeof listener !== 'function') throw new TypeError('Spaces: a listener must be a function.');
    this.#listeners = [...this.#listeners, listener];
    return () => {
      this.#listeners = this.#listeners.filter((fn) => fn !== listener);
    };
  }

  flush(): void {
    this.#queued = false;
    const sink = this.#sink,
      rel = this.#rel,
      un = this.#un;
    if (!rel.count && !un.count) return;
    if (!sink.online()) {
      // The link dropped since these were sent: reliable ones wait for it, unreliable ones are gone.
      for (const m of messages(rel.buf, 0, rel.pos)) {
        if (!sink.hold(m.peer, m.channel, rel.buf.slice(m.start, m.end))) this.stats.dropped++;
      }
      this.stats.dropped += un.count;
      rel.reset();
      un.reset();
      return;
    }
    if (un.count && sink.buffered() > HIGH_WATER) {
      this.stats.dropped += un.count;
      un.reset();
    }
    const n = rel.pos + un.pos;
    if (n && n + 1 <= FRAME_BYTES) {
      const f = new Uint8Array(n + 1);
      f.set(rel.buf.subarray(0, rel.pos), 1);
      f.set(un.buf.subarray(0, un.pos), 1 + rel.pos);
      this.#out(f);
    } else if (n) {
      this.#split(rel);
      this.#split(un);
    }
    rel.reset();
    un.reset();
  }

  /** A frame from Skalet. */
  receive(frame: Uint8Array): void {
    this.stats.framesIn++;
    this.stats.bytesIn += frame.length;
    if (frame[0] !== 0 || this.#ended) return;
    for (const m of messages(frame, 1, frame.length)) {
      const from = fromPeer(m.peer);
      if (from === null) continue;
      const bytes = frame.subarray(m.start, m.end);
      for (const fn of this.#listeners) {
        try {
          fn(from, m.channel, bytes, !m.unreliable);
        } catch (error) {
          report(error);
        }
      }
      if (this.#ended) return;
    }
  }

  /** The space is over: nothing more is sent or heard. */
  end(): void {
    this.#ended = true;
    this.#listeners = [];
    this.#rel.reset();
    this.#un.reset();
  }

  #put(to: BinaryTo, channel: number, bytes: Bytes, unreliable: boolean): void {
    const peer = peerOf(checkBinaryTo(to)),
      ch = checkChannel(channel),
      b = toBytes(bytes),
      sink = this.#sink;
    const max = sink.maxPayload();
    if (b.length > max) throw new RangeError('Spaces: ' + b.length + ' bytes is over the space limit of ' + max + '.');
    if (this.#ended) return;
    if (!sink.online()) {
      if (unreliable || !sink.hold(peer, ch, b.slice())) this.stats.dropped++;
      return;
    }
    (unreliable ? this.#un : this.#rel).put(ch, peer, b, unreliable);
    if (!this.#queued) {
      this.#queued = true;
      queueMicrotask(this.#flushNow);
    }
  }

  #out(f: Uint8Array): void {
    this.stats.framesOut++;
    this.stats.bytesOut += f.length;
    this.#sink.frame(f);
  }

  // A big batch goes as several frames, cut between messages: no frame is much bigger than its biggest message.
  #split(batch: Batch): void {
    let start = 0,
      last = 0;
    for (const m of messages(batch.buf, 0, batch.pos)) {
      if (m.end - start + 1 > FRAME_BYTES && last > start) {
        this.#out(frameOf(batch.buf, start, last));
        start = last;
      }
      last = m.end;
    }
    if (last > start) this.#out(frameOf(batch.buf, start, last));
  }
}

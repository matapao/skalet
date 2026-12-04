/**
 * The sending half of a connection. Messages go to the Spaces client's binary lane, which sends what one task sent as
 * one frame, reliable messages first. A message to yourself goes round through the loopback queue; before the space is
 * joined, and with autoFlush off, messages wait here until flush().
 */
import type { BinaryLane, BinaryTo } from '../spaces/index.ts';
import { Reader, Writer, toBytes, utf8len, utf8write, type Payload } from './codec.ts';
import type { ConnectionEvents } from './connection.ts';
import { Emitter } from './emitter.ts';
import { report } from './env.ts';
import { ALL, LEADER, LIMITS, MAX_CHANNEL, RULES } from './protocol.ts';

interface Held {
  readonly to: number;
  readonly channel: number;
  readonly bytes: Uint8Array;
  readonly unreliable: boolean;
}

/** The Spaces client's name for a destination. */
function dest(to: number): BinaryTo {
  if (to === ALL) return 'all';
  if (to === LEADER) return 'leader';
  return to === RULES ? 'rules' : to;
}

export abstract class Sender extends Emitter<ConnectionEvents> {
  id = 0;
  leaderId = 0;
  connected = false;
  maxMsg: number = LIMITS.message;
  /** The Spaces client's binary lane, once in the space. */
  protected bin: BinaryLane | null = null;
  /** stream() messages this side dropped, offline. */
  protected dropped = 0;
  readonly #loopback: boolean;
  readonly #autoFlush: boolean;
  #held: Held[] = [];
  #heldBytes = 0;
  #lb: Held[] = [];
  readonly #user = new Writer(512);
  readonly #text = new Writer(256);
  readonly #reader = new Reader();
  #inLoopback = false;
  #queued = false;
  readonly #flushNow = (): void => this.flush();

  constructor(loopback: boolean, autoFlush: boolean) {
    super();
    this.#loopback = loopback;
    this.#autoFlush = autoFlush;
  }

  begin(): Writer {
    return shrink(this.#user).reset();
  }

  send(to: number, channel: number, data?: Payload): void {
    this.#app(to, channel, data, false);
  }

  stream(to: number, channel: number, data?: Payload): void {
    this.#app(to, channel, data, true);
  }

  flush(): void {
    this.#queued = false;
    const bin = this.bin;
    if (bin && this.#held.length) {
      const held = this.#held;
      this.#held = [];
      this.#heldBytes = 0;
      for (const m of held) {
        if (m.unreliable && !this.connected) this.dropped++;
        else if (m.unreliable) bin.stream(dest(m.to), m.channel, m.bytes);
        else bin.send(dest(m.to), m.channel, m.bytes);
      }
    }
    bin?.flush();
    if (this.#lb.length) this.#runLoopback();
    shrink(this.#text);
  }

  #app(to: number, channel: number, data: Payload | undefined, unreliable: boolean): void {
    if (!Number.isInteger(channel) || channel < 0 || channel > MAX_CHANNEL) {
      throw new RangeError('net.js: a channel is 0 to ' + MAX_CHANNEL);
    }
    if (!Number.isInteger(to) || to < 0 || to > 255) {
      throw new RangeError('net.js: to must be ALL, LEADER, RULES or a member');
    }
    let b: Uint8Array;
    if (typeof data === 'string') {
      const w = this.#text.reset();
      w.ensure(utf8len(data));
      w.pos = utf8write(data, w.buf, 0);
      b = w.view();
    } else b = toBytes(data);
    const self = this.id !== 0 && (to === this.id || (to === LEADER && this.id === this.leaderId));
    if (b.length > this.maxMsg && !self) {
      throw new RangeError(`net.js: a message of ${b.length} bytes is over the space's limit of ${this.maxMsg}`);
    }
    if (unreliable && b.length > LIMITS.unreliablePayload) unreliable = false;
    if (this.#loopback && (self || to === ALL)) this.#lb.push({ to, channel, bytes: b.slice(), unreliable });
    if (!self) {
      const bin = this.bin;
      if (unreliable && !this.connected) this.dropped++;
      else if (bin && this.#autoFlush && !this.#held.length) {
        // The Spaces client copies the bytes into its frame: the caller's writer may be reused at once.
        if (unreliable) bin.stream(dest(to), channel, b);
        else bin.send(dest(to), channel, b);
      } else {
        if (this.#heldBytes > LIMITS.message) {
          // Bound what waits before the space is joined.
          this.#held = [];
          this.#heldBytes = 0;
        }
        this.#held.push({ to, channel, bytes: b.slice(), unreliable });
        this.#heldBytes += b.length;
      }
    }
    if (this.#autoFlush && !this.#queued) {
      this.#queued = true;
      void Promise.resolve().then(this.#flushNow);
    }
  }

  #runLoopback(): void {
    if (this.#inLoopback) return; // a handler that flushes: its messages wait for the next round
    this.#inLoopback = true;
    const queue = this.#lb;
    this.#lb = []; // handlers may send while these are read
    try {
      for (const m of queue) this.dispatch(this.id, m.channel, m.bytes, 0, m.bytes.length, !m.unreliable);
    } finally {
      this.#inLoopback = false;
    }
  }

  // The hot path: one Reader, rewound for each listener, nothing allocated.
  protected dispatch(from: number, channel: number, b: Uint8Array, s: number, e: number, reliable: boolean): void {
    const r = this.#reader;
    for (const fn of this.listeners('message')) {
      r.set(b, s, e);
      try {
        fn(from, channel, r, reliable);
      } catch (error) {
        report(error);
      }
    }
  }
}

// A writer that grew for one big message goes back to its normal size once it is empty.
function shrink(w: Writer): Writer {
  if (w.pos === 0 && w.buf.length > 65536) w.buf = new Uint8Array(2048);
  return w;
}

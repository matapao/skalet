// What a network space has sent that Skalet may not have yet: acts until their ack, and everything sent while the link
// is down (JSON-RPC messages and reliable binary ones, in the order sent), bounded, to go once the link is back.
import { PEER } from './protocol.ts';
import type { BinaryTo } from './types.ts';

/** What may wait while the link is down, in bytes; past it, more is refused. */
const OFFLINE_BYTES = 1 << 20;

/** A JSON-RPC message (an act has its seq and action text), or a reliable binary message. */
export type Waiting =
  | { readonly text: string; readonly size: number; readonly seq?: number; readonly action?: string }
  | { readonly to: BinaryTo; readonly channel: number; readonly bytes: Uint8Array; readonly size: number };

interface Sent {
  readonly seq: number;
  readonly text: string;
  readonly size: number;
  readonly action: string;
}

/** The SDK's name for a peer byte. */
export function toOf(peer: number): BinaryTo {
  if (peer === PEER.all) return 'all';
  if (peer === PEER.leader) return 'leader';
  return peer === PEER.rules ? 'rules' : peer;
}

export class Outbox {
  #sent: Sent[] = [];
  #waiting: Waiting[] = [];
  #bytes = 0;

  /** An act went on the live link: it is kept until Skalet acks it. */
  sent(seq: number, text: string, size: number, action: string): void {
    this.#sent.push({ seq, text, size, action });
  }

  /** While the link is down: keeps what was sent, or says there is no room. */
  hold(w: Waiting): boolean {
    if (this.#bytes + w.size > OFFLINE_BYTES) return false;
    this.#waiting.push(w);
    this.#bytes += w.size;
    return true;
  }

  /** Skalet has every act up to ack. */
  settle(ack: number): void {
    if (this.#sent.length) this.#sent = this.#sent.filter((s) => s.seq > ack);
  }

  /** A rejected act: its action's text, no longer waited for. */
  take(seq: number): string | undefined {
    const at = this.#sent.findIndex((s) => s.seq === seq);
    return at >= 0 ? this.#sent.splice(at, 1)[0]?.action : undefined;
  }

  /** The link dropped: acts Skalet may not have had wait again, before anything sent from now on. */
  lost(): void {
    const again: Waiting[] = this.#sent.map((s) => ({ text: s.text, size: s.size, seq: s.seq, action: s.action }));
    this.#sent = [];
    this.#waiting = [...again, ...this.#waiting];
    this.#bytes += again.reduce((n, w) => n + w.size, 0);
  }

  /** The link is back: what waited, in order, without the acts Skalet already has. */
  drain(ack: number): Waiting[] {
    const waiting = this.#waiting.filter((w) => !('seq' in w) || w.seq === undefined || w.seq > ack);
    this.#waiting = [];
    this.#bytes = 0;
    return waiting;
  }

  clear(): void {
    this.#sent = [];
    this.#waiting = [];
    this.#bytes = 0;
  }
}

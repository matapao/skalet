// For tests only, never bundled: an in-memory WebSocket pair. The client end is what the Spaces client sees (a
// WebSocketLike); the server end is the test server's. Each event arrives as a task of its own, in order, as a
// browser's do, so the promises one settles run before the next; a close arrives after what was sent before it. Tests
// read the frames each way, fake a backlog, and drop a link as a network does.
import type { WebSocketConstructor, WebSocketLike } from '../env.ts';

/** Every event of the pair, both ways, in one first-in first-out line of tasks. */
const scheduleTask = globalThis.setTimeout.bind(globalThis);
const later = (fn: () => void): void => {
  scheduleTask(fn, 0);
};

/** The server's end of one connection. */
export interface ServerEnd {
  /** The subprotocol the server picked. */
  readonly protocol: string;
  readonly url: string;
  /** Bytes the server end has not sent yet: tests raise it to fake a backed-up socket. */
  buffered: number;
  readonly closed: boolean;
  send(data: string | Uint8Array): void;
  close(code: number, reason?: string): void;
  /** Set by the server: what the client sent, and the end of the connection with its code. */
  onmessage: ((data: string | Uint8Array) => void) | null;
  onclose: ((code: number) => void) | null;
}

/** Picks a subprotocol from those offered, or refuses the connection with null. */
type Accept = (end: ServerEnd, offered: readonly string[]) => string | null;

export interface MemorySocket extends WebSocketLike {
  readonly url: string;
  /** Frames each way, for tests that read the wire. */
  readonly sent: (string | Uint8Array)[];
  readonly received: (string | Uint8Array)[];
  /** The link drops, as a network's does: the server hears 1006, and so does the page. */
  kill(): void;
}

/** A WebSocket class whose sockets reach accept, and the set of client ends open now. */
export function memorySockets(accept: Accept): { WebSocket: WebSocketConstructor; sockets: Set<MemorySocket> } {
  const sockets = new Set<MemorySocket>();

  class Client implements MemorySocket {
    binaryType = 'blob';
    readyState = 0;
    bufferedAmount = 0;
    protocol = '';
    onopen: WebSocketLike['onopen'] = null;
    onmessage: WebSocketLike['onmessage'] = null;
    onclose: WebSocketLike['onclose'] = null;
    onerror: WebSocketLike['onerror'] = null;
    readonly sent: (string | Uint8Array)[] = [];
    readonly received: (string | Uint8Array)[] = [];
    readonly url: string;
    readonly #server: Server;

    constructor(url: string, protocols?: string | string[]) {
      this.url = url;
      sockets.add(this);
      let offered: string[] = [];
      if (typeof protocols === 'string') offered = [protocols];
      else if (protocols !== undefined) offered = [...protocols];
      this.#server = new Server(this, url);
      setTimeout(() => {
        if (this.readyState !== 0) return;
        const picked = accept(this.#server, offered);
        if (picked === null) {
          this.readyState = 3;
          sockets.delete(this);
          this.onerror?.({});
          this.onclose?.({ code: 1006, reason: '' });
          return;
        }
        this.#server.picked(picked);
        this.protocol = picked;
        this.readyState = 1;
        this.onopen?.({});
      }, 0);
    }

    send(data: string | ArrayBuffer | Uint8Array): void {
      if (this.readyState === 0) throw new Error('InvalidStateError: still connecting');
      if (this.readyState !== 1) return;
      const copy = typeof data === 'string' ? data : (data instanceof Uint8Array ? data : new Uint8Array(data)).slice();
      this.sent.push(copy);
      later(() => this.#server.deliver(copy));
    }

    close(code = 1005, reason = ''): void {
      if (this.readyState > 1) return;
      const was = this.readyState;
      this.readyState = 2;
      if (was === 1) later(() => this.#server.ended(code));
      this.#finish(code, reason);
    }

    kill(): void {
      if (this.readyState > 1) return;
      this.readyState = 2;
      later(() => this.#server.ended(1006));
      this.#finish(1006, '');
    }

    /** From the server end: a frame for the page. */
    deliver(data: string | Uint8Array): void {
      if (this.readyState !== 1) return;
      this.received.push(data);
      const payload = typeof data === 'string' ? data : data.slice().buffer;
      this.onmessage?.({ data: payload });
    }

    /** The connection is over: the page hears it after what was on its way. */
    #finish(code: number, reason: string): void {
      sockets.delete(this);
      later(() => {
        if (this.readyState === 3) return;
        this.readyState = 3;
        this.onclose?.({ code, reason });
      });
    }

    /** From the server end: it closed the connection. */
    serverClosed(code: number, reason: string): void {
      if (this.readyState > 1) return;
      this.readyState = 2;
      this.#finish(code, reason);
    }
  }

  class Server implements ServerEnd {
    protocol = '';
    buffered = 0;
    closed = false;
    onmessage: ServerEnd['onmessage'] = null;
    onclose: ServerEnd['onclose'] = null;
    readonly url: string;
    readonly #client: Client;

    constructor(client: Client, url: string) {
      this.#client = client;
      this.url = url;
    }

    picked(protocol: string): void {
      this.protocol = protocol;
    }

    send(data: string | Uint8Array): void {
      if (this.closed) return;
      const copy = typeof data === 'string' ? data : data.slice();
      later(() => this.#client.deliver(copy));
    }

    close(code: number, reason = ''): void {
      if (this.closed) return;
      this.closed = true;
      later(() => this.#client.serverClosed(code, reason));
    }

    deliver(data: string | Uint8Array): void {
      if (!this.closed) this.onmessage?.(data);
    }

    ended(code: number): void {
      if (this.closed) return;
      this.closed = true;
      this.onclose?.(code);
    }
  }

  return { WebSocket: Client, sockets };
}

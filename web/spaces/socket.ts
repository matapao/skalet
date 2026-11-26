// One WebSocket's life for a network space: it opens with the subprotocols, numbers its requests (the hello is 1),
// matches their answers, and passes on notifications and binary frames. A request that hears nothing at all for
// ANSWER_MS means the link is half-open, and the socket gives up on it.
import { env, unref, type WebSocketConstructor, type WebSocketLike } from './env.ts';
import { SUBPROTOCOL } from './protocol.ts';
import { parse, request, SpaceError } from './rpc.ts';

/** A request that saw nothing at all come back for this long: the link is half-open, and the socket gives up. */
const ANSWER_MS = 5000;
/** The SDK's own close code for a link it gave up on. */
export const GAVE_UP = 4000;

export interface SocketHandlers {
  open(socket: Socket): void;
  notification(socket: Socket, method: string, params: Record<string, unknown>): void;
  binary(socket: Socket, frame: Uint8Array): void;
  closed(socket: Socket, code: number, reason: string): void;
}

/** How a request's answer is taken: at once, in the handler of the message that brought it. */
export type Answer = (error: SpaceError | null, result: unknown) => void;

interface Pending {
  readonly done: Answer;
  readonly timer: ReturnType<typeof setTimeout>;
}

export class Socket {
  readonly ws: WebSocketLike;
  /** When the socket last heard anything, by env.clock(). */
  lastRx: number;
  #next = 1;
  #closed = false;
  readonly #pending = new Map<number, Pending>();
  readonly #on: SocketHandlers;

  constructor(url: string, binary: boolean, WS: WebSocketConstructor, on: SocketHandlers) {
    this.#on = on;
    this.lastRx = env.clock();
    const ws = new WS(url, binary ? [SUBPROTOCOL.bin, SUBPROTOCOL.json] : [SUBPROTOCOL.json]);
    this.ws = ws;
    ws.binaryType = 'arraybuffer';
    ws.onopen = () => {
      if (!this.#closed) on.open(this);
    };
    ws.onmessage = (event) => {
      if (this.#closed) return;
      this.lastRx = env.clock();
      const data = event.data;
      if (typeof data === 'string') this.#text(data);
      else if (data instanceof Uint8Array) on.binary(this, data);
      else if (data instanceof ArrayBuffer || Object.prototype.toString.call(data) === '[object ArrayBuffer]') {
        on.binary(this, new Uint8Array(data as ArrayBuffer));
      }
    };
    ws.onclose = (event) => this.#gone(event.code ?? 1006, event.reason ?? '');
    ws.onerror = () => {}; // a close follows
  }

  /** The server picked the binary subprotocol. */
  get binary(): boolean {
    return this.ws.protocol === SUBPROTOCOL.bin;
  }

  get closed(): boolean {
    return this.#closed;
  }

  send(data: string | Uint8Array): void {
    if (this.#closed) return;
    try {
      this.ws.send(data);
    } catch {
      // closing: the close handler deals with it
    }
  }

  /** A request whose answer done takes at once, before any message after it is handled. */
  call(method: string, params: unknown, done: Answer): void {
    if (this.#closed) {
      done(new SpaceError('connection', 'Spaces: the connection is closed.'), null);
      return;
    }
    const id = this.#next++,
      sent = env.clock();
    const timer = setTimeout(() => {
      if (this.#pending.has(id) && this.lastRx <= sent) this.close(GAVE_UP, 'Skalet stopped answering.');
    }, ANSWER_MS);
    unref(timer);
    this.#pending.set(id, { done, timer });
    this.send(request(id, method, params));
  }

  request(method: string, params?: unknown): Promise<unknown> {
    return new Promise((resolve, reject) => {
      this.call(method, params, (error, result) => {
        if (error) reject(error);
        else resolve(result);
      });
    });
  }

  /** Closes the socket from this side, at once: the space hears it as closed with code. */
  close(code: number, reason: string): void {
    if (this.#closed) return;
    try {
      this.ws.close(code === 1000 || (code >= 3000 && code <= 4999) ? code : 1000, reason);
    } catch {
      // already closing
    }
    this.#gone(code, reason);
  }

  #text(text: string): void {
    const m = parse(text);
    if (!m) return;
    if (m.kind === 'notification') {
      this.#on.notification(this, m.method, m.params);
      return;
    }
    const p = this.#pending.get(m.id);
    if (!p) return;
    this.#pending.delete(m.id);
    clearTimeout(p.timer);
    if (m.kind === 'result') p.done(null, m.result);
    else p.done(m.error, null);
  }

  #gone(code: number, reason: string): void {
    if (this.#closed) return;
    this.#closed = true;
    const ws = this.ws;
    ws.onopen = ws.onmessage = ws.onclose = null;
    const pending = [...this.#pending.values()];
    this.#pending.clear();
    for (const p of pending) {
      clearTimeout(p.timer);
      p.done(new SpaceError('connection', 'Spaces: the connection closed (' + code + ').'), null);
    }
    this.#on.closed(this, code, reason);
  }
}

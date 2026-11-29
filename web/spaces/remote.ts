// A space on the network: one WebSocket to the page's own front, JSON-RPC in text frames and, with bin.v1, the binary
// lane in binary frames. join() resolves once Skalet holds the member and its first full state is in. A lost link
// reconnects with the resume token (450 ms × the attempt, at most 8 attempts); what was sent meanwhile goes once the
// link is back, acts Skalet had not acked first, in the order sent. The token is kept in session storage, so a
// reload resumes as well.
import { checkChannel, checkTo, isMemberNumber, jsonText, utf8Length } from './checks.ts';
import { SpaceClock } from './clock.ts';
import { Emitter } from './emitter.ts';
import { env, unref, type WebSocketConstructor } from './env.ts';
import { Lane, type LaneSink } from './lane.ts';
import { Outbox, toOf } from './outbox.ts';
import { clearToken, loadToken, saveToken, socketUrl, type Link } from './link.ts';
import { helloParams, linkCredential, type Credential } from './hello.ts';
import { CLOSE, CLOSED_REASONS, DEFAULT_LIMITS, FEATURE, RECONNECT, REJECT_CODES } from './protocol.ts';
import { readHello, readMembers, whole, type Hello } from './read.ts';
import { actMessage, record, sendMessage, SpaceError, unreadable } from './rpc.ts';
import { GAVE_UP, Socket, type SocketHandlers } from './socket.ts';
import type {
  BinaryLane,
  ClosedReason,
  Handover,
  Json,
  JoinOptions,
  Limits,
  Member,
  MemberInfo,
  RejectCode,
  Snapshot,
  Space,
  SpaceEvents,
  SpaceTime,
  Status,
  To,
} from './types.ts';

/** From opening a socket to its hello's result. */
const HELLO_MS = 10_000;

export class RemoteSpace implements Space {
  readonly id: string;
  readonly local = false;
  member: MemberInfo = { id: '', n: 1, name: '', role: 'participant', kind: 'person' };
  members: readonly Member[] = [];
  state: Json = null;
  leader: number | null = null;
  rules: { readonly id: string | null } = { id: null };
  status: Status = 'connecting';
  features: readonly string[] = [];
  limits: Limits = DEFAULT_LIMITS;
  declare readonly binary?: BinaryLane;

  readonly #events = new Emitter<SpaceEvents>();
  readonly #options: JoinOptions;
  readonly #WS: WebSocketConstructor;
  readonly #url: string;
  #socket: Socket | null = null;
  #lane: Lane | null = null;
  #token: string | null = null;
  #seq = 0;
  #ack = 0;
  #tick = 0;
  readonly #outbox = new Outbox();
  #attempt = 0;
  #lastCode = 0;
  #retry: ReturnType<typeof setTimeout> | null = null;
  #note: { readonly reason: ClosedReason; readonly message: string } | null = null;
  readonly #clock = new SpaceClock();
  #unwake: (() => void) | null = null;
  #ended = false;
  #first: { resolve(): void; reject(error: unknown): void } | null = null;

  private constructor(link: Link, options: JoinOptions) {
    this.#options = options;
    this.id = link.space ?? '';
    const WS = options.WebSocket ?? env.WebSocket();
    if (!WS) throw new SpaceError('connection', 'Spaces: this page has no WebSocket.');
    this.#WS = WS;
    this.#url = socketUrl(link.href);
  }

  /** Joins the space a link names: with this page's resume token where it has one, else the link's credential. */
  static async join(link: Link, options: JoinOptions): Promise<RemoteSpace> {
    const space = new RemoteSpace(link, options);
    const first = new Promise<void>((resolve, reject) => {
      space.#first = { resolve, reject };
    });
    first.catch(() => {}); // awaited below, once the member is held
    const stored = loadToken(space.id),
      given = linkCredential(link, options);
    try {
      if (stored) {
        try {
          await space.#open({ resume: stored });
        } catch (error) {
          // A refused resume (the member is gone) falls back on the link; a connection that failed does not.
          if (!(error instanceof SpaceError) || error.rpc === undefined || !given) throw error;
          clearToken(space.id);
          await space.#open(given);
        }
      } else if (given) await space.#open(given);
      else throw new SpaceError('invalid', 'Spaces: this link has no invite or ticket, and this page holds no member.');
      await first;
    } catch (error) {
      const refused = error instanceof SpaceError && error.rpc !== undefined;
      space.#end(refused ? 'refused' : 'lost', error instanceof Error ? error.message : String(error), 0);
      throw error;
    }
    space.#unwake = env.wake(() => space.#wake());
    return space;
  }

  on<K extends keyof SpaceEvents>(event: K, listener: SpaceEvents[K]): () => void {
    return this.#events.on(event, listener);
  }

  act(action: unknown): void {
    const text = jsonText(action),
      seq = this.#seq + 1;
    const message = actMessage(seq, text);
    const size = this.#fits(message);
    if (this.#ended) return;
    this.#seq = seq;
    if (this.#sendText(message, size, seq, text)) return;
    const rejection = { seq, code: 'unavailable' as const, message: 'Spaces: too much waits to be sent.' };
    queueMicrotask(() => this.#events.emit('rejected', { ...rejection, action: JSON.parse(text) as Json }));
  }

  send(to: To, channel: number, data: unknown): void {
    const message = sendMessage(checkTo(to), checkChannel(channel), jsonText(data));
    const size = this.#fits(message);
    if (!this.#ended) this.#sendText(message, size);
  }

  async resync(): Promise<Snapshot> {
    const socket = this.#live();
    const result = record(await socket.request('space.resync'));
    if (!result) throw unreadable('resync answer');
    // A state that came in meanwhile is newer than this answer.
    const tick = whole(result.tick);
    if (socket === this.#socket && tick !== null && tick >= this.#tick) {
      const ack = whole(result.ack);
      if (ack !== null) this.#settle(ack);
      this.#full(result);
    }
    return { tick: this.#tick, ack: this.#ack, members: this.members, state: this.state };
  }

  async time(): Promise<SpaceTime> {
    if (this.#ended) throw new SpaceError('ended', 'Spaces: this space has ended.');
    const socket = this.#socket;
    if (socket && this.status === 'connected' && this.features.includes(FEATURE.time)) {
      const t = env.clock();
      const r = record(await socket.request('space.time', { t }));
      if (typeof r?.time !== 'number' || !Number.isFinite(r.time)) throw unreadable('time');
      this.#clock.heard(r.time, typeof r.t === 'number' ? r.t : t);
    }
    return this.#clock.now();
  }

  async handover(): Promise<Handover> {
    const r = record(await this.#ask(FEATURE.handover, 'space.handover'));
    if (typeof r?.link !== 'string' || typeof r.ticket !== 'string') throw unreadable('hand-over');
    return { link: r.link, ticket: r.ticket };
  }

  async proof(): Promise<string> {
    const r = record(await this.#ask(FEATURE.proof, 'space.proof'));
    if (typeof r?.proof !== 'string') throw unreadable('proof');
    return r.proof;
  }

  /** A request of a feature's own, which this Skalet turned on. */
  #ask(feature: string, method: string): Promise<unknown> {
    const socket = this.#live();
    if (!this.features.includes(feature)) {
      throw new SpaceError('unsupported', 'Spaces: this Skalet has no ' + feature + '.');
    }
    return socket.request(method);
  }

  /**
   * space.leave, then the socket closes at once with 1000: Skalet reads the request before the close, and a page that
   * is going away can't wait for the answer.
   */
  leave(): Promise<void> {
    if (this.#ended) return Promise.resolve();
    const socket = this.#socket;
    if (socket && this.status === 'connected') {
      this.#lane?.flush();
      socket.call('space.leave', undefined, () => {});
    }
    this.#end('left', 'This member left.', CLOSE.left);
    return Promise.resolve();
  }

  /* ---- connecting ---- */

  /** One connection, until its hello's result: then this space holds it. */
  #open(credential: Credential): Promise<void> {
    return new Promise((resolve, reject) => {
      let settled = false;
      const fail = (error: SpaceError): void => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        reject(error);
      };
      const handlers: SocketHandlers = {
        open: (s) => {
          const sent = env.clock();
          // Taken at once: the full state right behind the result finds the member held.
          s.call('space.hello', helloParams(this.id, credential, this.#options), (error, result) => {
            if (settled) return;
            if (this.#ended) {
              fail(new SpaceError('ended', 'Spaces: this space has ended.'));
              s.close(1000, 'ended');
              return;
            }
            const hello = error ? null : readHello(result);
            if (!hello) {
              fail(error ?? unreadable('hello result'));
              s.close(1000, 'refused'); // Skalet ends a connection whose hello it refused anyway
              return;
            }
            settled = true;
            clearTimeout(timer);
            this.#held(s, hello, sent);
            resolve();
          });
        },
        notification: (s, method, params) => {
          if (s === this.#socket) this.#notification(method, params);
        },
        binary: (s, frame) => {
          if (s === this.#socket) this.#lane?.receive(frame);
        },
        closed: (s, code, reason) => {
          if (s === this.#socket) this.#lost(code, reason);
          else fail(new SpaceError('connection', 'Spaces: the connection closed (' + code + ') ' + reason));
        },
      };
      let socket: Socket;
      try {
        socket = new Socket(this.#url, this.#options.binary === true, this.#WS, handlers);
      } catch (error) {
        // A malformed address, or a plain socket from an https page.
        const why = error instanceof Error ? error.message : 'no socket';
        reject(new SpaceError('connection', 'Spaces: cannot connect: ' + why));
        return;
      }
      const timer = setTimeout(() => socket.close(GAVE_UP, 'no hello in time'), HELLO_MS);
      unref(timer);
    });
  }

  #held(socket: Socket, hello: Hello, sent: number): void {
    const before = this.leader;
    this.#socket = socket;
    this.#attempt = 0;
    this.member = hello.member;
    this.features = hello.features;
    this.limits = hello.limits;
    this.rules = hello.rules;
    this.#clock.heard(hello.time, sent);
    this.#token = hello.resume;
    saveToken(this.id, hello.resume);
    this.#settle(hello.ack);
    this.#seq = Math.max(this.#seq, this.#ack);
    if (!this.#lane && this.features.includes(FEATURE.bin) && socket.binary) {
      this.#lane = new Lane(this.#sink());
      Object.defineProperty(this, 'binary', { value: this.#lane, enumerable: true });
    }
    this.leader = this.features.includes(FEATURE.leader) ? hello.leader : null;
    // What waited goes before anything a listener sends on hearing the link is back.
    const was = this.status;
    this.status = 'connected';
    this.#replay();
    if (was !== 'connected') this.#events.emit('status', 'connected');
    if (this.leader !== before && this.leader !== null && this.members.length) this.#events.emit('leader', this.leader);
  }

  #sink(): LaneSink {
    return {
      online: () => this.#socket !== null && this.status === 'connected',
      buffered: () => this.#socket?.ws.bufferedAmount ?? 0,
      maxPayload: () => this.limits.binaryBytes,
      frame: (bytes) => this.#socket?.send(bytes),
      hold: (peer, channel, bytes) =>
        !this.#ended && this.#outbox.hold({ to: toOf(peer), channel, bytes, size: bytes.length }),
    };
  }

  /** What waited while the link was down, now it is back: acts Skalet already has are left out. */
  #replay(): void {
    for (const w of this.#outbox.drain(this.#ack)) {
      if ('text' in w) this.#sendText(w.text, w.size, w.seq, w.action);
      else this.#lane?.send(w.to, w.channel, w.bytes);
    }
  }

  /** A JSON-RPC message: now, or once the link is back. False when there is no room for it. */
  #sendText(text: string, size: number, seq?: number, action?: string): boolean {
    const socket = this.#socket;
    if (socket && this.status === 'connected') {
      this.#lane?.flush(); // the binary lane's messages sent before this one go first
      socket.send(text);
      if (seq !== undefined) this.#outbox.sent(seq, text, size, action ?? 'null');
      return true;
    }
    return this.#outbox.hold(seq === undefined ? { text, size } : { text, size, seq, action: action ?? 'null' });
  }

  #fits(message: string): number {
    const size = utf8Length(message);
    if (size > this.limits.jsonBytes) {
      throw new RangeError('Spaces: ' + size + ' bytes is over the space limit of ' + this.limits.jsonBytes + '.');
    }
    return size;
  }

  #live(): Socket {
    if (this.#ended) throw new SpaceError('ended', 'Spaces: this space has ended.');
    const socket = this.#socket;
    if (!socket || this.status !== 'connected') throw new SpaceError('connection', 'Spaces: not connected just now.');
    return socket;
  }

  /* ---- what Skalet sends ---- */

  #notification(method: string, p: Record<string, unknown>): void {
    switch (method) {
      case 'space.state': {
        const ack = whole(p.ack);
        if (ack !== null) this.#settle(ack);
        if ('state' in p) this.#full(p);
        else if ('delta' in p && this.features.includes(FEATURE.delta)) {
          this.#tick = whole(p.tick) ?? this.#tick;
          const delta = (p.delta ?? null) as Json;
          this.#events.emit('state', this.state, { tick: this.#tick, ack: this.#ack, delta });
        }
        break;
      }
      case 'space.members': {
        const members = readMembers(p.members);
        if (members) this.#setMembers(members);
        break;
      }
      case 'space.leader': {
        // 0 (or null) is no leader: the last participant left.
        let leader: number | null | undefined;
        if (isMemberNumber(p.leader)) leader = p.leader;
        else if (p.leader === 0 || p.leader === null) leader = null;
        if (this.features.includes(FEATURE.leader) && leader !== undefined && leader !== this.leader) {
          this.leader = leader;
          this.#events.emit('leader', leader);
        }
        break;
      }
      case 'space.message': {
        const from = isMemberNumber(p.from) || p.from === 'rules' ? p.from : null;
        const channel = whole(p.channel);
        if (from === null || channel === null || channel > 255) break;
        this.#events.emit('message', from, channel, (p.data ?? null) as Json);
        break;
      }
      case 'space.rejected': {
        const seq = whole(p.seq);
        if (seq === null || typeof p.code !== 'string' || !REJECT_CODES.includes(p.code)) break;
        const action = this.#outbox.take(seq),
          message = typeof p.message === 'string' ? p.message : '';
        this.#events.emit('rejected', {
          seq,
          code: p.code as RejectCode,
          message,
          ...(action !== undefined ? { action: JSON.parse(action) as Json } : {}),
        });
        break;
      }
      case 'space.closed':
        this.#note = {
          reason: CLOSED_REASONS.includes(String(p.reason)) ? (p.reason as ClosedReason) : 'closed',
          message: typeof p.message === 'string' ? p.message : 'The space closed.',
        };
        break;
      default:
        break; // a notification for a newer client
    }
  }

  /** A full state: its members, then the state. */
  #full(p: Record<string, unknown>): void {
    this.#tick = whole(p.tick) ?? this.#tick;
    const members = readMembers(p.members);
    if (members) this.#setMembers(members);
    this.state = (p.state ?? null) as Json;
    this.#first?.resolve();
    this.#first = null;
    this.#events.emit('state', this.state, { tick: this.#tick, ack: this.#ack });
  }

  #setMembers(members: readonly Member[]): void {
    if (JSON.stringify(members) === JSON.stringify(this.members)) return;
    this.members = members;
    this.#events.emit('members', members);
  }

  /** Skalet has every act up to ack. */
  #settle(ack: number): void {
    if (ack <= this.#ack) return;
    this.#ack = ack;
    this.#outbox.settle(ack);
  }

  /* ---- losing the link, and the end ---- */

  #lost(code: number, reason: string): void {
    this.#socket = null;
    if (this.#ended) return;
    const note = this.#note;
    if (note) return this.#end(note.reason, note.message, code);
    if (code === CLOSE.left) return this.#end('left', reason || 'Skalet ended this member.', code);
    if (code === CLOSE.replaced) return this.#end('replaced', 'This member connected again elsewhere.', code);
    if (code === CLOSE.closed) return this.#end('closed', reason || 'The space closed.', code);
    if (code === CLOSE.expired) return this.#end('credential-expired', 'This member’s credential expired.', code);
    // Binary messages still in this task's frame wait too, after the acts sent before them.
    this.#lane?.flush();
    this.#outbox.lost();
    this.#lastCode = code;
    this.#setStatus('reconnecting');
    this.#scheduleRetry();
  }

  #scheduleRetry(): void {
    this.#attempt++;
    if (this.#attempt > RECONNECT.attempts) {
      this.#end('lost', 'Spaces: Skalet could not be reached again.', this.#lastCode);
      return;
    }
    const delay = Math.min(RECONNECT.stepMs * this.#attempt, RECONNECT.maxMs);
    this.#retry = setTimeout(() => {
      this.#retry = null;
      this.#reconnect();
    }, delay);
  }

  #reconnect(): void {
    const token = this.#token;
    if (this.#ended || !token) return;
    this.#open({ resume: token }).catch((error: unknown) => {
      if (this.#ended) return;
      if (error instanceof SpaceError && error.rpc !== undefined) {
        let reason: ClosedReason = 'refused';
        if (error.code === 'expired') reason = 'credential-expired';
        else if (error.code === 'closed') reason = 'closed';
        this.#end(reason, error.message, 0);
      } else this.#scheduleRetry();
    });
  }

  /** The page may have its network back: try again now rather than at the next attempt's time. */
  #wake(): void {
    if (this.#retry === null || this.#ended) return;
    clearTimeout(this.#retry);
    this.#retry = null;
    this.#reconnect();
  }

  #setStatus(status: Status): void {
    if (this.status === status) return;
    this.status = status;
    this.#events.emit('status', status);
  }

  #end(reason: ClosedReason, message: string, code: number): void {
    if (this.#ended) return;
    this.#ended = true;
    if (this.#retry !== null) clearTimeout(this.#retry);
    this.#retry = null;
    this.#unwake?.();
    this.#unwake = null;
    const socket = this.#socket;
    this.#socket = null;
    socket?.close(1000, 'ended');
    this.#lane?.end();
    this.#outbox.clear();
    // A lost link may resume after a reload; a replaced member is held, by its other connection.
    if (reason !== 'lost' && reason !== 'replaced') clearToken(this.id);
    this.#first?.reject(new SpaceError('ended', message));
    this.#first = null;
    this.#setStatus('disconnected');
    this.#events.emit('closed', { reason, message, code });
    this.#events.clear();
  }
}

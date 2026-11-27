// join({ via: 'parent' }): the space a parent page shares with this frame through spaces.bridge(). The frame asks
// its parent with a MessageChannel's port, again whenever the parent says it is ready, and the first welcome wins.
// The space it gets has the same API as any other and holds no secrets: the parent keeps the connection.
import { BRIDGE } from './bridge.ts';
import {
  asJson,
  checkBinaryTo,
  checkChannel,
  checkTo,
  isMemberNumber,
  jsonText,
  toBytes,
  utf8Length,
} from './checks.ts';
import { Emitter } from './emitter.ts';
import { env, randomHex, report, type MessageEventLike, type PortLike } from './env.ts';
import { readLimits, readMemberInfo, readMembers, readRules, whole } from './read.ts';
import { REJECT_CODES } from './protocol.ts';
import { actMessage, record, sendMessage, SpaceError } from './rpc.ts';
import type {
  BinaryLane,
  BinaryListener,
  BinaryStats,
  BinaryTo,
  Bytes,
  ClosedReason,
  Handover,
  Json,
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

const STATUSES: readonly string[] = ['connecting', 'connected', 'reconnecting', 'disconnected'];

/** The parent's origin to post to, where the browser names it; else any. */
function parentOrigin(): string {
  const first = env.location()?.ancestorOrigins?.[0];
  return first && first !== 'null' ? first : '*';
}

export function joinViaParent(): Promise<Space> {
  const win = env.window(),
    parent = win?.parent,
    Channel = env.MessageChannel();
  if (!win || !parent || parent === win || !Channel) {
    return Promise.reject(new SpaceError('invalid', "Spaces: via 'parent' is for a page in a frame."));
  }
  const doc = randomHex(8),
    target = parentOrigin();
  return new Promise((resolve) => {
    const ports: PortLike[] = [];
    let done = false;
    const ask = (): void => {
      if (done) return;
      const { port1, port2 } = new Channel();
      ports.push(port1);
      port1.onmessage = (event) => {
        const m = record(event.data);
        if (done || m?.t !== 'welcome') return;
        const space = BridgedSpace.from(port1, m.space);
        if (!space) return;
        done = true;
        for (const p of ports) if (p !== port1) p.close();
        win.removeEventListener?.('message', onReady);
        resolve(space);
      };
      parent.postMessage({ [BRIDGE.key]: 'hello', version: BRIDGE.version, doc }, target, [port2]);
    };
    const onReady = (event: MessageEventLike): void => {
      if (event.source === parent && record(event.data)?.[BRIDGE.key] === 'ready') ask();
    };
    win.addEventListener?.('message', onReady);
    ask();
  });
}

/** The binary lane through the parent: what is sent during one task goes over as one message, as one frame. */
class FrameLane implements BinaryLane {
  readonly stats: BinaryStats = { framesIn: 0, framesOut: 0, bytesIn: 0, bytesOut: 0, dropped: 0 };
  #listeners: readonly BinaryListener[] = [];
  #batch: Record<string, unknown>[] = [];
  readonly #space: BridgedSpace;

  constructor(space: BridgedSpace) {
    this.#space = space;
  }

  send(to: BinaryTo, channel: number, bytes: Bytes): void {
    this.#put(to, channel, bytes, true);
  }

  stream(to: BinaryTo, channel: number, bytes: Bytes): void {
    this.#put(to, channel, bytes, false);
  }

  flush(): void {
    this.#space.post({ t: 'flush' });
  }

  /** Posts the messages of this task, if any: before anything else goes to the parent. */
  drain(): Record<string, unknown> | null {
    if (!this.#batch.length) return null;
    const messages = this.#batch;
    this.#batch = [];
    this.stats.framesOut++;
    return { t: 'binary', messages };
  }

  on(event: 'message', listener: BinaryListener): () => void {
    if (event !== 'message') throw new RangeError("Spaces: the binary lane's one event is 'message'.");
    this.#listeners = [...this.#listeners, listener];
    return () => {
      this.#listeners = this.#listeners.filter((fn) => fn !== listener);
    };
  }

  receive(from: number | 'rules' | 'skalet', channel: number, bytes: Uint8Array, reliable: boolean): void {
    this.stats.framesIn++;
    this.stats.bytesIn += bytes.length;
    for (const fn of this.#listeners) {
      try {
        fn(from, channel, bytes, reliable);
      } catch (error) {
        report(error);
      }
    }
  }

  end(): void {
    this.#listeners = [];
  }

  #put(to: BinaryTo, channel: number, bytes: Bytes, reliable: boolean): void {
    const target = checkBinaryTo(to),
      ch = checkChannel(channel),
      b = toBytes(bytes),
      max = this.#space.limits.binaryBytes;
    if (b.length > max) throw new RangeError('Spaces: ' + b.length + ' bytes is over the space limit of ' + max + '.');
    this.stats.bytesOut += b.length;
    if (!this.#batch.length) queueMicrotask(() => this.#space.post(null));
    this.#batch.push({ to: target, channel: ch, bytes: b.slice(), reliable });
  }
}

class BridgedSpace implements Space {
  readonly id: string;
  readonly member: MemberInfo;
  members: readonly Member[];
  state: Json;
  leader: number | null;
  readonly rules: { readonly id: string | null };
  readonly local: boolean;
  status: Status;
  readonly features: readonly string[];
  readonly limits: Limits;
  declare readonly binary?: BinaryLane;

  readonly #port: PortLike;
  readonly #events = new Emitter<SpaceEvents>();
  readonly #calls = new Map<number, { resolve(value: unknown): void; reject(error: SpaceError): void }>();
  #lane: FrameLane | null = null;
  #next = 1;
  #ended = false;

  /** A space from the parent's welcome, or null when the welcome is not one. */
  static from(port: PortLike, value: unknown): BridgedSpace | null {
    const s = record(value),
      member = readMemberInfo(s?.member);
    if (!s || !member || typeof s.id !== 'string') return null;
    return new BridgedSpace(port, s, member);
  }

  private constructor(port: PortLike, s: Record<string, unknown>, member: MemberInfo) {
    this.#port = port;
    this.id = s.id as string;
    this.member = member;
    this.members = readMembers(s.members) ?? [];
    this.state = (s.state ?? null) as Json;
    this.leader = isMemberNumber(s.leader) ? s.leader : null;
    this.rules = readRules(s.rules);
    this.local = s.local === true;
    this.status = typeof s.status === 'string' && STATUSES.includes(s.status) ? (s.status as Status) : 'connected';
    const features = Array.isArray(s.features) ? (s.features as unknown[]) : [];
    this.features = features.filter((f): f is string => typeof f === 'string');
    this.limits = readLimits(s.limits);
    if (s.binary === true) {
      this.#lane = new FrameLane(this);
      Object.defineProperty(this, 'binary', { value: this.#lane, enumerable: true });
    }
    port.onmessage = (event) => this.#message(event.data);
  }

  on<K extends keyof SpaceEvents>(event: K, listener: SpaceEvents[K]): () => void {
    return this.#events.on(event, listener);
  }

  act(action: unknown): void {
    const text = jsonText(action);
    // The parent numbers the act: allow for a long seq.
    this.#fits(actMessage(999_999_999, text));
    this.post({ t: 'act', action: JSON.parse(text) as Json });
  }

  send(to: To, channel: number, data: unknown): void {
    const target = checkTo(to),
      ch = checkChannel(channel),
      text = jsonText(data);
    this.#fits(sendMessage(target, ch, text));
    this.post({ t: 'send', to: target, channel: ch, data: JSON.parse(text) as Json });
  }

  async resync(): Promise<Snapshot> {
    const r = record(await this.#call('resync'));
    return {
      tick: whole(r?.tick) ?? 0,
      ack: whole(r?.ack) ?? 0,
      members: readMembers(r?.members) ?? this.members,
      state: asJson(r?.state ?? null),
    };
  }

  async time(): Promise<SpaceTime> {
    const r = record(await this.#call('time'));
    return { time: typeof r?.time === 'number' ? r.time : env.now(), rtt: typeof r?.rtt === 'number' ? r.rtt : 0 };
  }

  /**
   * The frame's view ends at once, as a page that is going away can't wait; the parent keeps its place, closes the
   * port, and holds what comes for the frame's next page.
   */
  leave(): Promise<void> {
    if (!this.#ended) {
      this.post({ t: 'call', id: this.#next++, method: 'leave' });
      this.#end('left', 'This page left the space; the page around it stays.', 0, false);
    }
    return Promise.resolve();
  }

  /** Only the page that holds the connection hands its place over, or proves it: a frame never holds a credential. */
  handover(): Promise<Handover> {
    return Promise.reject(new SpaceError('forbidden', "Spaces: a framed page doesn't hand over its parent's place."));
  }

  proof(): Promise<string> {
    return Promise.reject(new SpaceError('forbidden', "Spaces: a framed page doesn't prove its parent's place."));
  }

  /** To the parent, while the bridge lasts: the binary messages sent before it first. null: only those. */
  post(message: Record<string, unknown> | null): void {
    if (this.#ended) return;
    const binary = this.#lane?.drain();
    // oxlint-disable-next-line unicorn/require-post-message-target-origin -- a MessagePort has no target origin
    if (binary) this.#port.postMessage(binary);
    // oxlint-disable-next-line unicorn/require-post-message-target-origin -- a MessagePort has no target origin
    if (message) this.#port.postMessage(message);
  }

  #fits(message: string): void {
    const size = utf8Length(message);
    if (size > this.limits.jsonBytes) {
      throw new RangeError('Spaces: ' + size + ' bytes is over the space limit of ' + this.limits.jsonBytes + '.');
    }
  }

  #call(method: string): Promise<unknown> {
    if (this.#ended) return Promise.reject(new SpaceError('ended', 'Spaces: this space has ended.'));
    const id = this.#next++;
    return new Promise((resolve, reject) => {
      this.#calls.set(id, { resolve, reject });
      this.post({ t: 'call', id, method });
    });
  }

  #message(data: unknown): void {
    const m = record(data);
    if (!m || this.#ended) return;
    switch (m.t) {
      case 'state': {
        this.state = (m.state ?? null) as Json;
        const u = record(m.update),
          delta = u && 'delta' in u ? { delta: (u.delta ?? null) as Json } : {};
        const update = { tick: whole(u?.tick) ?? 0, ack: whole(u?.ack) ?? 0, ...delta };
        this.#events.emit('state', this.state, update);
        break;
      }
      case 'members': {
        const members = readMembers(m.members);
        if (members) {
          this.members = members;
          this.#events.emit('members', members);
        }
        break;
      }
      case 'leader':
        if (isMemberNumber(m.leader) || m.leader === null) {
          this.leader = m.leader;
          this.#events.emit('leader', m.leader);
        }
        break;
      case 'message':
        if ((isMemberNumber(m.from) || m.from === 'rules') && typeof m.channel === 'number') {
          this.#events.emit('message', m.from, m.channel, (m.data ?? null) as Json);
        }
        break;
      case 'rejected': {
        const r = record(m.rejection),
          seq = whole(r?.seq);
        if (!r || seq === null || typeof r.code !== 'string' || !REJECT_CODES.includes(r.code)) break;
        this.#events.emit('rejected', {
          seq,
          code: r.code as RejectCode,
          message: typeof r.message === 'string' ? r.message : '',
          ...('action' in r ? { action: (r.action ?? null) as Json } : {}),
        });
        break;
      }
      case 'binary': {
        const from = isMemberNumber(m.from) || m.from === 'rules' || m.from === 'skalet' ? m.from : null;
        if (from !== null && typeof m.channel === 'number' && m.bytes instanceof Uint8Array) {
          this.#lane?.receive(from, m.channel, m.bytes, m.reliable !== false);
        }
        break;
      }
      case 'status':
        if (typeof m.status === 'string' && STATUSES.includes(m.status) && m.status !== this.status) {
          this.status = m.status as Status;
          this.#events.emit('status', this.status);
        }
        break;
      case 'reply': {
        const id = typeof m.id === 'number' ? m.id : -1,
          call = this.#calls.get(id);
        if (!call) break;
        this.#calls.delete(id);
        const e = record(m.error);
        if (e) {
          const message = typeof e.message === 'string' ? e.message : 'Spaces: that failed.';
          call.reject(new SpaceError(typeof e.code === 'string' ? e.code : 'error', message));
        } else call.resolve(m.value);
        break;
      }
      case 'closed': {
        const c = record(m.closed);
        const reason = (typeof c?.reason === 'string' ? c.reason : 'closed') as ClosedReason;
        this.#end(reason, typeof c?.message === 'string' ? c.message : '', whole(c?.code) ?? 0);
        break;
      }
      case 'end':
        this.#end('detached', 'The page ended the bridge.', 0);
        break;
      default:
        break;
    }
  }

  /** The end of the frame's view; close: of the port too, but after a leave, which the parent's end still reads. */
  #end(reason: ClosedReason, message: string, code: number, close = true): void {
    if (this.#ended) return;
    this.#ended = true;
    this.#lane?.end();
    for (const call of this.#calls.values()) call.reject(new SpaceError('ended', 'Spaces: this space has ended.'));
    this.#calls.clear();
    if (close) this.#port.close();
    if (this.status !== 'disconnected') {
      this.status = 'disconnected';
      this.#events.emit('status', 'disconnected');
    }
    this.#events.emit('closed', { reason, message, code });
    this.#events.clear();
  }
}

// For tests only, never bundled: an in-memory Skalet for the Spaces protocol. Spaces the test opens (or POST
// /.skalet/spaces through its fetch), connections through an in-memory WebSocket pair, the subprotocols, the hello and
// its credentials, JSON-RPC 2.0, the binary lane, shared-state-v1's ticks and the close codes, with the words and
// codes internal/spaces answers with, copied by hand: no test runs the two side by side.
import type { FetchLike } from '../env.ts';
import { memorySockets, type MemorySocket, type ServerEnd } from './socket.ts';
import { TestSpace, type Held, type Link, type SpaceLimits } from './space.ts';

interface ServerOptions {
  /** How long an away leader keeps the role. Default 2500, as Skalet. */
  readonly leaderGraceMs?: number;
  /** shared-state-v1's tick, in ms. Default 50. */
  readonly tickMs?: number;
  /** A connection's hello must come within this. Default 5000. */
  readonly helloMs?: number;
  /** The listener's base address, for links. */
  readonly base?: string;
}

export interface OpenRequest {
  readonly rules?: string | null;
  readonly config?: unknown;
  readonly members?: { readonly participants?: number; readonly observers?: number };
  readonly binary?: boolean;
  readonly graceSeconds?: number;
  /** Finer than graceSeconds, for tests. */
  readonly graceMs?: number;
  readonly code?: boolean;
  readonly limits?: Partial<SpaceLimits>;
}

interface OpenedSpace {
  readonly space: string;
  readonly invite: string;
  readonly link: string;
  readonly code?: string;
}

const BIN = 'skalet.spaces.v1.bin',
  JSON_LANE = 'skalet.spaces.v1.json';
const ERR = { invalid: -32600, method: -32601, params: -32602, protocol: -32010, expired: -32011 } as const;
const FULL = -32012;
/** The features this server has: deltas are not among them. */
const OFFERED = ['leader.v1', 'time.v1'];
/** A connection's unreliable binary is dropped past this backlog. */
const HIGH_WATER = 16_384;
/** Binary frames a second, per connection: the binary lane's own budget beside messagesPerSecond. */
const FRAMES_PER_SECOND = 240;
const LIMITS: SpaceLimits = { jsonBytes: 16_384, binaryBytes: 1_048_576, messagesPerSecond: 60 };
const encoder = new TextEncoder();

const token = (bytes: number): string => {
  let s = '';
  for (const b of crypto.getRandomValues(new Uint8Array(bytes))) s += (b + 256).toString(16).slice(1);
  return s;
};
const object = (v: unknown): Record<string, unknown> | null =>
  v !== null && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : null;
const whole = (v: unknown): number | null => (typeof v === 'number' && Number.isSafeInteger(v) && v >= 0 ? v : null);
const memberNumber = (v: unknown): v is number => typeof v === 'number' && Number.isInteger(v) && v >= 1 && v <= 253;

/** One connection, from its socket's open to its close. */
class Conn implements Link {
  features: ReadonlySet<string> = new Set();
  member: Held | null = null;
  space: TestSpace | null = null;
  closed = false;
  helloTimer: ReturnType<typeof setTimeout> | undefined;
  readonly rate = { start: 0, count: 0 };
  readonly frames = { start: 0, count: 0 };
  #rel: Uint8Array[] = [];
  #un: Uint8Array[] = [];
  #scheduled = false;

  readonly end: ServerEnd;
  readonly server: SpacesServer;

  constructor(end: ServerEnd, server: SpacesServer) {
    this.end = end;
    this.server = server;
  }

  text(json: string): void {
    if (this.closed) return;
    this.flush(); // binary messages queued before this one go first
    this.end.send(json);
  }

  message(channel: number, from: number, payload: Uint8Array, unreliable: boolean): boolean {
    if (this.closed) return false;
    if (unreliable && this.end.buffered > HIGH_WATER) {
      this.server.dropped++;
      return false;
    }
    const head: number[] = [channel, from];
    let v = payload.length * 2 + (unreliable ? 1 : 0);
    while (v >= 128) {
      head.push((v % 128) | 128);
      v = Math.floor(v / 128);
    }
    head.push(v);
    const m = new Uint8Array(head.length + payload.length);
    m.set(head);
    m.set(payload, head.length);
    (unreliable ? this.#un : this.#rel).push(m);
    if (!this.#scheduled) {
      this.#scheduled = true;
      queueMicrotask(() => this.flush());
    }
    return true;
  }

  /** Everything routed here since the last flush, as one frame: reliable messages first. */
  flush(): void {
    this.#scheduled = false;
    const parts = [...this.#rel, ...this.#un];
    this.#rel = [];
    this.#un = [];
    if (!parts.length || this.closed) return;
    const frame = new Uint8Array(1 + parts.reduce((n, p) => n + p.length, 0));
    let at = 1;
    for (const p of parts) {
      frame.set(p, at);
      at += p.length;
    }
    this.end.send(frame);
  }

  result(id: unknown, result: unknown): void {
    this.text(JSON.stringify({ jsonrpc: '2.0', id, result }));
  }

  error(id: unknown, code: number, word: string, message: string): void {
    this.text(JSON.stringify({ jsonrpc: '2.0', id, error: { code, message, data: { code: word } } }));
  }

  close(code: number, reason: string): void {
    if (this.closed) return;
    this.flush();
    this.end.close(code, reason);
    this.gone();
  }

  /** The connection ended: a member it held is away now. */
  gone(): void {
    if (this.closed) return;
    this.closed = true;
    this.server.conns.delete(this);
    clearTimeout(this.helloTimer);
    const m = this.member;
    if (m && m.link === this) this.space?.away(m);
  }
}

export class SpacesServer {
  readonly WebSocket;
  /** The pages' ends of the connections open now. */
  readonly sockets: Set<MemorySocket>;
  readonly spaces = new Map<string, TestSpace>();
  readonly conns = new Set<Conn>();
  /** Unreliable binary messages dropped behind a backlog. */
  dropped = 0;
  /** While true, new connections are refused, as a Skalet that is down. */
  refusing = false;
  /** Connections asked for, refused ones too. */
  attempts = 0;
  readonly base: string;
  readonly #o: ServerOptions;
  readonly #timer: ReturnType<typeof setInterval>;

  constructor(o: ServerOptions = {}) {
    this.#o = o;
    this.base = o.base ?? 'http://app.test/';
    const pair = memorySockets((end, offered) => this.#accept(end, offered));
    this.WebSocket = pair.WebSocket;
    this.sockets = pair.sockets;
    this.#timer = setInterval(() => {
      for (const space of this.spaces.values()) space.publish();
    }, o.tickMs ?? 50);
  }

  open(r: OpenRequest = {}): OpenedSpace {
    const id = token(6),
      invite = token(24),
      code = r.code ? 'ABCD' : undefined;
    const space = new TestSpace({
      id,
      invite,
      rules: r.rules ?? null,
      config: r.config,
      participants: r.members?.participants ?? 8,
      observers: r.members?.observers ?? 4,
      binary: r.binary ?? false,
      graceMs: r.graceMs ?? (r.graceSeconds ?? 90) * 1000,
      leaderGraceMs: this.#o.leaderGraceMs ?? 2500,
      limits: { ...LIMITS, ...r.limits },
      ...(code ? { code } : {}),
    });
    this.spaces.set(id, space);
    const link = this.base + '#skalet.space=' + id + '&skalet.invite=' + invite;
    return { space: id, invite, link, ...(code ? { code } : {}) };
  }

  /** A one-time ticket for a member of that name and role. */
  ticket(space: string, name: string, role: 'participant' | 'observer' = 'participant', ms = 30_000): string {
    const t = token(24);
    this.spaces.get(space)?.tickets.set(t, { name, role, expires: Date.now() + ms });
    return t;
  }

  close(space: string, reason = 'closed', message = 'The owner closed this space.'): void {
    this.spaces.get(space)?.close(reason, message);
  }

  /** The member's credential expired: its connection closes with 4003, and it is gone. */
  expire(space: string, n: number): void {
    const s = this.spaces.get(space),
      m = s?.byN(n);
    if (!s || !m) return;
    const link = m.link;
    s.leave(m);
    link?.close(4003, 'expired');
  }

  /** Tears the test down: every timer ends, and each connection still open closes as going away (1001). */
  stop(): void {
    clearInterval(this.#timer);
    for (const space of this.spaces.values()) space.dispose();
    for (const conn of this.conns) conn.close(1001, 'stopping');
  }

  /** POST /.skalet/spaces and GET /.skalet/spaces/<id>, as a page's fetch reaches them. */
  readonly fetch: FetchLike = (url, init) => Promise.resolve(this.#http(url, init.method, init.headers, init.body));

  #http(url: string, method: string, headers: Record<string, string>, body?: string) {
    const answer = (status: number, value: unknown) => ({
      status,
      ok: status >= 200 && status < 300,
      text: () => Promise.resolve(JSON.stringify(value)),
    });
    const path = new URL(url, this.base).pathname;
    if (method === 'POST' && path === '/.skalet/spaces') {
      let b: Record<string, unknown> | null = null;
      try {
        b = object(JSON.parse(body ?? ''));
      } catch {
        b = null;
      }
      if (!b || typeof b.listener !== 'string' || (b.rules !== null && b.rules !== 'shared-state-v1')) {
        return answer(400, { error: 'Send rules and a listener.' });
      }
      const members = object(b.members);
      const opened = this.open({
        rules: b.rules,
        config: b.config,
        binary: b.binary === true,
        code: b.code === true,
        ...(typeof b.graceSeconds === 'number' ? { graceSeconds: b.graceSeconds } : {}),
        ...(members
          ? { members: { participants: whole(members.participants) ?? 8, observers: whole(members.observers) ?? 4 } }
          : {}),
      });
      return answer(201, { space: opened.space, link: opened.link, ...(opened.code ? { code: opened.code } : {}) });
    }
    const get = /^\/\.skalet\/spaces\/([0-9a-f]{12})$/.exec(path);
    if (method === 'GET' && get) {
      const space = this.spaces.get(get[1] ?? '');
      const auth = headers.authorization ?? '',
        credential = auth.startsWith('Bearer ') ? auth.slice(7) : '';
      const known =
        !!space &&
        !space.closed &&
        !!credential &&
        (credential === space.o.invite ||
          space.tickets.has(credential) ||
          [...space.members.values()].some((m) => m.resume === credential));
      if (!space || !known) return answer(404, { error: 'No such space here, or not for this credential.' });
      const code = space.o.code ? { code: space.o.code } : {};
      return answer(200, { space: space.o.id, listener: 'main', rules: space.o.rules, members: space.list(), ...code });
    }
    return answer(404, { error: 'Not found.' });
  }

  // Skalet picks the first subprotocol it speaks, in the page's order.
  #accept(end: ServerEnd, offered: readonly string[]): string | null {
    this.attempts++;
    const picked = offered.find((p) => p === BIN || p === JSON_LANE) ?? null;
    if (!picked || this.refusing) return null;
    const conn = new Conn(end, this);
    this.conns.add(conn);
    end.onmessage = (data) => this.#receive(conn, data);
    end.onclose = () => conn.gone();
    conn.helloTimer = setTimeout(() => {
      if (!conn.member) conn.close(1008, 'no hello in time');
    }, this.#o.helloMs ?? 5000);
    return picked;
  }

  #receive(conn: Conn, data: string | Uint8Array): void {
    if (conn.closed) return;
    if (typeof data !== 'string') return this.#binary(conn, data);
    const limits = conn.space?.o.limits ?? LIMITS;
    if (encoder.encode(data).length > limits.jsonBytes) return conn.close(1009, 'message too big');
    const now = Date.now();
    if (now - conn.rate.start >= 1000) Object.assign(conn.rate, { start: now, count: 0 });
    if (++conn.rate.count > limits.messagesPerSecond) return conn.close(1008, 'rate');
    let msg: unknown;
    try {
      msg = JSON.parse(data);
    } catch {
      return conn.close(1007, 'invalid JSON');
    }
    const m = object(msg);
    if (!m || m.jsonrpc !== '2.0' || typeof m.method !== 'string') {
      const id = m && (typeof m.id === 'number' || typeof m.id === 'string') ? m.id : null;
      conn.error(id, ERR.invalid, 'invalid-request', 'Not a JSON-RPC message.');
      if (!conn.member) conn.close(1008, 'protocol');
      return;
    }
    const id = 'id' in m ? m.id : undefined,
      params = object(m.params) ?? {};
    const member = conn.member,
      space = conn.space;
    if (!member || !space) {
      if (m.method === 'space.hello' && id !== undefined) return this.#hello(conn, id, params);
      if (id !== undefined) conn.error(id, ERR.protocol, 'protocol', 'Say space.hello first.');
      return conn.close(1008, 'protocol');
    }
    this.#call(conn, member, space, m.method, id, params);
  }

  // Refusals as internal/spaces makes them: what isn't a hello is protocol; a space, link, ticket or place that isn't
  // there (any more) is expired, and closes with 4003; the rest close with 1008.
  #hello(conn: Conn, id: unknown, p: Record<string, unknown>): void {
    const refuse = (code: number, word: string, message: string): void => {
      conn.error(id, code, word, message);
      conn.close(word === 'expired' ? 4003 : 1008, message);
    };
    const c = object(p.credential);
    const name = typeof c?.name === 'string' ? c.name.trim() : '',
      length = name.replace(/[\uD800-\uDBFF][\uDC00-\uDFFF]/g, '_').length;
    const invite = typeof c?.invite === 'string';
    if (
      p.protocol !== 1 ||
      !c ||
      (invite && (length < 1 || length > 24 || (c.role !== 'participant' && c.role !== 'observer')))
    ) {
      return refuse(ERR.protocol, 'protocol', 'Invalid hello.');
    }
    const space = typeof p.space === 'string' ? this.spaces.get(p.space) : undefined;
    if (!space || space.closed) return refuse(ERR.expired, 'expired', "This space doesn't exist here, or has closed.");
    const expect = object(p.expect);
    if (expect && expect.rules !== space.o.rules) {
      return refuse(ERR.protocol, 'protocol', 'This space runs other rules.');
    }
    let m: Held | null | undefined;
    let role = 'participant';
    if (typeof c.resume === 'string') {
      m = [...space.members.values()].find((x) => x.resume === c.resume);
      if (!m) return refuse(ERR.expired, 'expired', 'This place has expired. Join again from your link.');
      const old = m.link;
      m.link = null;
      old?.close(4001, 'Connected again elsewhere.');
    } else if (typeof c.ticket === 'string') {
      const t = space.tickets.get(c.ticket);
      space.tickets.delete(c.ticket);
      if (!t || t.expires < Date.now())
        return refuse(ERR.expired, 'expired', 'This ticket has expired or was used. Join again.');
      role = t.role;
      m = space.add(t.name, t.role, token(24));
    } else if (invite) {
      if (c.invite !== space.o.invite) return refuse(ERR.expired, 'expired', 'This link is invalid or has expired.');
      role = String(c.role);
      m = space.add(name, c.role as 'participant' | 'observer', token(24));
    } else return refuse(ERR.protocol, 'protocol', 'A hello needs a credential.');
    if (!m) return refuse(FULL, 'full', 'This space has no free place for a ' + role + '.');
    const asked = Array.isArray(p.features) ? (p.features as unknown[]) : [];
    const bin = conn.end.protocol === BIN && space.o.binary && asked.includes('bin.v1');
    const offered = OFFERED.filter((f) => asked.includes(f));
    conn.features = new Set(['members.v1', 'state.v1', ...(bin ? ['bin.v1'] : []), ...offered]);
    clearTimeout(conn.helloTimer);
    conn.member = m;
    conn.space = space;
    const before = space.leader;
    space.connected(m, conn);
    conn.result(id, {
      protocol: 1,
      features: [...conn.features],
      member: { id: m.id, n: m.n, name: m.name, role: m.role, kind: m.kind },
      resume: m.resume,
      ack: m.ack,
      ...(conn.features.has('leader.v1') && space.leader ? { leader: space.leader } : {}),
      rules: { id: space.o.rules },
      limits: space.o.limits,
      time: Date.now(),
    });
    space.greet(m);
    space.announce(m);
    if (space.leader !== before && space.leader) {
      for (const other of space.members.values()) {
        if (other !== m && other.link?.features.has('leader.v1')) {
          other.link.text(JSON.stringify({ jsonrpc: '2.0', method: 'space.leader', params: { leader: space.leader } }));
        }
      }
    }
  }

  #call(conn: Conn, m: Held, space: TestSpace, method: string, id: unknown, p: Record<string, unknown>): void {
    const request = id !== undefined;
    switch (method) {
      case 'space.act': {
        const seq = whole(p.seq);
        if (seq !== null && 'action' in p) space.act(m, seq, p.action);
        return;
      }
      case 'space.send': {
        const to = p.to === 'all' || p.to === 'leader' || memberNumber(p.to) ? p.to : null;
        const channel = whole(p.channel);
        if (to !== null && channel !== null && channel <= 255) space.sendJson(m, to, channel, p.data ?? null);
        return;
      }
      case 'space.resync':
        if (request) conn.result(id, { tick: space.tick, ack: m.ack, members: space.list(), state: space.state() });
        return;
      case 'space.time':
        if (request) conn.result(id, { t: p.t ?? null, time: Date.now() });
        return;
      case 'space.leave':
        if (!request) return;
        conn.result(id, null);
        space.leave(m);
        return conn.close(1000, 'left');
      case 'space.hello':
        if (request) conn.error(id, ERR.protocol, 'protocol', 'This connection already holds a member.');
        return;
      default:
        if (request) conn.error(id, ERR.method, 'method-not-found', 'No method ' + method + '.');
    }
  }

  #binary(conn: Conn, frame: Uint8Array): void {
    const now = Date.now();
    if (now - conn.frames.start >= 1000) Object.assign(conn.frames, { start: now, count: 0 });
    if (++conn.frames.count > FRAMES_PER_SECOND) return conn.close(1008, 'Too many binary frames.');
    if (conn.end.protocol !== BIN) return conn.close(1003, 'binary frame on the JSON lane');
    const m = conn.member,
      space = conn.space;
    if (!m || !space) return conn.close(1008, 'no binary lane');
    // A .bin connection that didn't ask for bin.v1 has no binary lane: its frames go nowhere.
    if (!conn.features.has('bin.v1') || frame[0] !== 0) return;
    let q = 1;
    while (q + 3 <= frame.length) {
      const channel = frame[q]!,
        peer = frame[q + 1]!;
      q += 2;
      let lenflags = 0,
        mul = 1;
      for (let i = 0; ; i++) {
        if (q >= frame.length || i === 6) return;
        const c = frame[q++]!;
        lenflags += (c & 127) * mul;
        if (c < 128) break;
        mul *= 128;
      }
      const len = Math.floor(lenflags / 2);
      if (len > space.o.limits.binaryBytes) return conn.close(1009, 'payload too big');
      if (q + len > frame.length) return;
      space.route(m, peer, channel, frame.subarray(q, q + len), lenflags % 2 === 1);
      q += len;
      if (conn.closed) return;
    }
  }
}

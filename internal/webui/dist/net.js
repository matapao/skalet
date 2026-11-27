// web/net/env.ts
var env = globalThis;
function clock() {
  return env.performance.now();
}
function report(error) {
  env.setTimeout(() => {
    throw error;
  }, 0);
}

// web/net/pack.ts
var SMALL = 16;
function put(w, v, f32) {
  if (v === null || v === void 0) w.u8(0);
  else if (typeof v === "boolean") w.u8(v ? 2 : 1);
  else if (typeof v === "number") {
    if (Number.isInteger(v) && v >= 0 && v < 256 - SMALL && !Object.is(v, -0)) w.u8(SMALL + v);
    else if (Number.isInteger(v) && Math.abs(v) < 2 ** 52 && !Object.is(v, -0)) w.u8(3).svarint(v);
    else if (f32 || Math.fround(v) === v) w.u8(5).f32(v);
    else w.u8(4).f64(v);
  } else if (typeof v === "string") w.u8(6).str(v);
  else if (v instanceof Uint8Array) w.u8(9).bytes(v);
  else if (Array.isArray(v)) {
    w.u8(7).varint(v.length);
    for (const x of v) put(w, x, f32);
  } else if (typeof v === "object") {
    const o = v, keys = Object.keys(o).filter((k) => o[k] !== void 0);
    w.u8(8).varint(keys.length);
    for (const k of keys) put(w.str(k), o[k], f32);
  } else throw new TypeError("@skalet/net: cannot send a " + typeof v);
}
function get(r, depth) {
  const t = r.u8();
  if (t >= SMALL) return t - SMALL;
  switch (t) {
    case 1:
      return false;
    case 2:
      return true;
    case 3:
      return r.svarint();
    case 4:
      return r.f64();
    case 5:
      return r.f32();
    case 6:
      return r.str();
    case 9:
      return r.bytes().slice();
    case 7:
    case 8: {
      const n = r.varint();
      if (n > r.left() || depth > 64) return null;
      const items = [];
      for (let i = 0; i < n && !r.overrun; i++) items.push(t === 7 ? get(r, depth + 1) : [r.str(), get(r, depth + 1)]);
      return t === 7 ? items : Object.fromEntries(items);
    }
    default:
      return null;
  }
}
var pack = { write: (w, v) => put(w, v, false), read: (r) => get(r, 0) };
var pack32 = { write: (w, v) => put(w, v, true), read: (r) => get(r, 0) };
var json = {
  write: (w, v) => {
    w.str(JSON.stringify(v) ?? "null");
  },
  read: (r) => {
    try {
      return JSON.parse(r.str());
    } catch {
      return null;
    }
  }
};

// web/net/protocol.ts
var ALL = 0;
var LEADER = 255;
var RULES = 254;
var MAX_MEMBER = 253;
var MAX_CHANNEL = 255;
var LIMITS = {
  /** stream() payloads larger than this are sent reliably instead. */
  unreliablePayload: 1e3,
  /** The largest message, until the space's limits say otherwise. */
  message: 1 << 20
};
function seqOk(a, b) {
  return (a - b & 65535) < 32768;
}
function seqNewer(a, b) {
  const d = a - b & 65535;
  return d !== 0 && d < 32768;
}
var Cursor = class {
  buf = new Uint8Array(0);
  pos = 0;
  limit = 0;
  channel = 0;
  peer = 0;
  start = 0;
  end = 0;
  unreliable = false;
  reset(buf, pos, limit) {
    this.buf = buf;
    this.pos = pos;
    this.limit = limit;
    return this;
  }
  /** Moves to the next message. False at the end of the frame, or where it is cut short or malformed. */
  next() {
    const b = this.buf;
    const limit = this.limit;
    let q = this.pos;
    if (q + 3 > limit) return false;
    this.channel = b[q];
    this.peer = b[q + 1];
    q += 2;
    let lenflags = 0;
    let mul = 1;
    for (let i = 0; ; i++) {
      if (q >= limit || i === 6) return false;
      const c = b[q++];
      lenflags += (c & 127) * mul;
      if (c < 128) break;
      mul *= 128;
    }
    const end = q + Math.floor(lenflags / 2);
    if (end > limit) return false;
    this.start = q;
    this.end = end;
    this.unreliable = lenflags % 2 === 1;
    this.pos = end;
    return true;
  }
};

// web/net/channels.ts
function channels(net, names, options = {}) {
  const first = options.first ?? 0, codec = options.codec ?? pack;
  if (new Set(names).size !== names.length) throw new RangeError("@skalet/net: channel names must differ");
  if (!Number.isInteger(first) || first < 0 || first + names.length - 1 > MAX_CHANNEL) {
    throw new RangeError(
      "@skalet/net: these names take channels " + first + " to " + (first + names.length - 1) + ", past " + MAX_CHANNEL
    );
  }
  const types = /* @__PURE__ */ Object.create(null);
  const listeners = names.map(() => []);
  names.forEach((name, i) => {
    types[name] = first + i;
  });
  const index = (name) => {
    const t = types[name];
    if (t === void 0) throw new RangeError("@skalet/net: no channel " + String(name));
    return t;
  };
  const out = (name, value, to, reliable) => {
    const w = net.begin();
    codec.write(w, value);
    if (reliable) net.send(to, index(name), w);
    else net.stream(to, index(name), w);
  };
  const onMessage = (from, type, r, reliable) => {
    const list = listeners[type - first];
    if (!list?.length) return;
    const value = codec.read(r);
    for (const fn of list) {
      try {
        fn(value, from, reliable);
      } catch (error) {
        report(error);
      }
    }
  };
  net.on("message", onMessage);
  const ch = {
    types,
    send: (name, value, to = ALL) => out(name, value, to, true),
    stream: (name, value, to = ALL) => out(name, value, to, false),
    on(name, fn) {
      const i = index(name) - first;
      listeners[i] = [...listeners[i], fn];
      return ch;
    },
    off(name, fn) {
      const i = index(name) - first;
      listeners[i] = listeners[i].filter((f) => f !== fn);
      return ch;
    },
    close: () => {
      net.off("message", onMessage);
    }
  };
  return ch;
}

// web/spaces/env.ts
var g = globalThis;
function sessionStore() {
  try {
    const s = g.sessionStorage;
    if (!s) return null;
    s.setItem("skalet.space.probe", "1");
    s.removeItem("skalet.space.probe");
    return s;
  } catch {
    return null;
  }
}
var browser = {
  WebSocket: () => g.WebSocket,
  fetch: () => g.fetch ? g.fetch.bind(globalThis) : void 0,
  location: () => g.location,
  storage: sessionStore,
  window: () => g.window,
  MessageChannel: () => g.MessageChannel,
  wake(fn) {
    const visible = () => {
      if (g.document?.visibilityState !== "hidden") fn();
    };
    g.addEventListener?.("online", fn);
    g.addEventListener?.("pageshow", fn);
    g.document?.addEventListener("visibilitychange", visible);
    return () => {
      g.removeEventListener?.("online", fn);
      g.removeEventListener?.("pageshow", fn);
      g.document?.removeEventListener("visibilitychange", visible);
    };
  },
  clock: () => performance.now(),
  now: () => Date.now()
};
var env2 = { ...browser };
function unref(timer) {
  timer?.unref?.();
}
function randomHex(n) {
  const bytes = crypto.getRandomValues(new Uint8Array(n));
  let s = "";
  for (const b of bytes) s += (b + 256).toString(16).slice(1);
  return s;
}
function report2(error) {
  setTimeout(() => {
    throw error;
  }, 0);
}

// web/spaces/protocol.ts
var PROTOCOL = 1;
var PATH = "/.skalet/spaces";
var SUBPROTOCOL = { bin: "skalet.spaces.v1.bin", json: "skalet.spaces.v1.json" };
var CLIENT = { name: "skalet-spaces", version: "0.1.0" };
var FEATURE = {
  members: "members.v1",
  state: "state.v1",
  delta: "state.delta.v1",
  bin: "bin.v1",
  leader: "leader.v1",
  time: "time.v1",
  handover: "handover.v1",
  proof: "proof.v1"
};
var PEER = { all: 0, skalet: 0, rules: 254, leader: 255, maxMember: 253 };
var CLOSE = {
  left: 1e3,
  stopping: 1001,
  binaryOnJson: 1003,
  invalidJson: 1007,
  policy: 1008,
  tooBig: 1009,
  replaced: 4001,
  closed: 4002,
  expired: 4003
};
var ERROR = {
  parse: -32700,
  "invalid-request": -32600,
  "method-not-found": -32601,
  "invalid-params": -32602,
  protocol: -32010,
  expired: -32011,
  full: -32012,
  forbidden: -32013,
  closed: -32014,
  rate: -32015,
  unavailable: -32016,
  taken: -32017
};
var DEFAULT_LIMITS = { jsonBytes: 16384, binaryBytes: 1048576, messagesPerSecond: 60 };
var RECONNECT = { stepMs: 450, maxMs: 5e3, attempts: 8 };
var NAME_MAX = 24;
var DEFAULT_NAME = "Guest";
var SPACE_ID = /^[0-9a-f]{12}$/;
var REJECT_CODES = ["invalid-action", "stale-action", "forbidden", "unavailable"];
var CLOSED_REASONS = ["closed", "idle", "expired", "app-stopped", "app-updated"];
var SHARED_STATE = "shared-state-v1";

// web/spaces/rpc.ts
var SpaceError = class extends Error {
  name = "SpaceError";
  code;
  /** The JSON-RPC error code, for an error from Skalet. */
  rpc;
  constructor(code, message, rpc) {
    super(message);
    this.code = code;
    this.rpc = rpc;
  }
};
function unreadable(what) {
  return new SpaceError("protocol", "Spaces: Skalet sent a " + what + " this SDK cannot read.");
}
function request(id, method, params) {
  return JSON.stringify(params === void 0 ? { jsonrpc: "2.0", id, method } : { jsonrpc: "2.0", id, method, params });
}
function actMessage(seq, action) {
  return '{"jsonrpc":"2.0","method":"space.act","params":{"seq":' + seq + ',"action":' + action + "}}";
}
function sendMessage(to, channel, data) {
  const params = '{"to":' + JSON.stringify(to) + ',"channel":' + channel + ',"data":' + data + "}";
  return '{"jsonrpc":"2.0","method":"space.send","params":' + params + "}";
}
var WORDS = new Map(Object.entries(ERROR).map(([word2, code]) => [code, word2]));
function toError(value) {
  const e = record(value);
  const rpc = typeof e?.code === "number" ? e.code : ERROR.protocol;
  const data = record(e?.data);
  const word2 = typeof data?.code === "string" ? data.code : WORDS.get(rpc) ?? "protocol";
  const message = typeof e?.message === "string" && e.message ? e.message : "Skalet refused this (" + word2 + ").";
  return new SpaceError(word2, message, rpc);
}
function record(value) {
  const plain = value !== null && typeof value === "object" && !Array.isArray(value);
  return plain ? value : null;
}
function parse(text) {
  let value;
  try {
    value = JSON.parse(text);
  } catch {
    return null;
  }
  const m = record(value);
  if (!m || m.jsonrpc !== "2.0") return null;
  if (typeof m.method === "string") {
    if ("id" in m) return null;
    return { kind: "notification", method: m.method, params: record(m.params) ?? {} };
  }
  if (typeof m.id !== "number") return null;
  if ("error" in m) return { kind: "error", id: m.id, error: toError(m.error) };
  if ("result" in m) return { kind: "result", id: m.id, result: m.result };
  return null;
}

// web/spaces/bridge.ts
var BRIDGE = { key: "skalet.spaces", version: 1 };
var HOLD = { messages: 1024, bytes: 4 << 20 };
function describe(space) {
  return {
    id: space.id,
    member: space.member,
    members: space.members,
    state: space.state,
    leader: space.leader,
    rules: space.rules,
    local: space.local,
    status: space.status,
    features: space.features,
    limits: space.limits,
    binary: space.binary !== void 0
  };
}
function origins(frame) {
  const sandbox = frame.getAttribute?.("sandbox");
  if (typeof sandbox === "string" && !sandbox.split(/\s+/).includes("allow-same-origin")) {
    return { expect: "null", target: "*" };
  }
  try {
    const url = new URL(frame.src ?? "", env2.location()?.href);
    if (url.protocol === "http:" || url.protocol === "https:") return { expect: url.origin, target: url.origin };
  } catch {
  }
  return { expect: null, target: "*" };
}
function bridge(frame, space, options = {}) {
  const win = env2.window();
  if (!win?.addEventListener || !win.removeEventListener) {
    throw new Error("Spaces: bridge() needs a page with a window.");
  }
  let port = null, doc = "", on = true;
  const post = (message) => {
    port?.postMessage(message);
  };
  let held = [], heldBytes = 0;
  const keep = (message, bytes = 0) => {
    if (port) return post(message);
    held.push({ message, bytes });
    heldBytes += bytes;
    while (held.length > HOLD.messages) heldBytes -= held.shift()?.bytes ?? 0;
    while (heldBytes > HOLD.bytes) {
      const oldest = held.findIndex((h) => h.bytes > 0);
      heldBytes -= held.splice(oldest, 1)[0]?.bytes ?? 0;
    }
  };
  const unsubscribe = [
    space.on("state", (state, update) => post({ t: "state", state, update })),
    space.on("members", (members2) => post({ t: "members", members: members2 })),
    space.on("leader", (leader) => post({ t: "leader", leader })),
    space.on("message", (from, channel, data) => keep({ t: "message", from, channel, data })),
    space.on("rejected", (rejection) => keep({ t: "rejected", rejection })),
    space.on("status", (status) => post({ t: "status", status })),
    space.on("closed", (closed) => keep({ t: "closed", closed }))
  ];
  if (space.binary) {
    unsubscribe.push(
      // A view of a received frame would clone the whole frame: the message's own bytes go.
      space.binary.on("message", (from, channel, bytes, reliable) => {
        const message = { t: "binary", from, channel, bytes: bytes.slice(), reliable };
        if (reliable) keep(message, bytes.length);
        else post(message);
      })
    );
  }
  const detach = () => {
    port?.close();
    port = null;
    doc = "";
  };
  const reply = (id, call2) => {
    call2.then(
      (value) => post({ t: "reply", id, value: value ?? null }),
      (error) => post({
        t: "reply",
        id,
        error: {
          code: error instanceof SpaceError ? error.code : "error",
          message: error instanceof Error ? error.message : "Spaces: that failed."
        }
      })
    );
  };
  const binary = (b) => {
    const lane = space.binary;
    if (!lane || !b || !(b.bytes instanceof Uint8Array)) return;
    try {
      if (b.reliable === true) lane.send(b.to, b.channel, b.bytes);
      else lane.stream(b.to, b.channel, b.bytes);
    } catch {
    }
  };
  const handle = (data) => {
    const m = record(data);
    if (!m) return;
    try {
      if (m.t === "act") space.act(m.action);
      else if (m.t === "send") space.send(m.to, m.channel, m.data);
      else if (m.t === "binary" && Array.isArray(m.messages)) {
        for (const item of m.messages) binary(record(item));
      } else if (m.t === "flush") space.binary?.flush();
      else if (m.t === "call" && typeof m.id === "number") {
        if (m.method === "resync") reply(m.id, space.resync());
        else if (m.method === "time") reply(m.id, space.time());
        else if (m.method === "leave") {
          post({ t: "reply", id: m.id, value: null });
          detach();
          options.onLeave?.();
        }
      }
    } catch {
    }
  };
  const { expect, target } = origins(frame);
  const onMessage = (event) => {
    if (!on || !frame.contentWindow || event.source !== frame.contentWindow) return;
    if (expect !== null && event.origin !== expect) return;
    const m = record(event.data), next = event.ports[0];
    if (!m || m[BRIDGE.key] !== "hello" || m.version !== BRIDGE.version || !next) return;
    const id = typeof m.doc === "string" ? m.doc : "";
    if (port && id && id === doc) {
      next.close();
      return;
    }
    port?.close();
    port = next;
    doc = id;
    next.onmessage = (e) => {
      if (port === next) handle(e.data);
    };
    post({ t: "welcome", space: describe(space) });
    for (const { message } of held) post(message);
    held = [];
    heldBytes = 0;
  };
  win.addEventListener("message", onMessage);
  frame.contentWindow?.postMessage({ [BRIDGE.key]: "ready" }, target);
  return () => {
    if (!on) return;
    on = false;
    for (const off of unsubscribe) off();
    win.removeEventListener?.("message", onMessage);
    post({ t: "end" });
    detach();
    held = [];
  };
}

// web/spaces/checks.ts
var encoder = new TextEncoder();
function isMemberNumber(n) {
  return typeof n === "number" && Number.isInteger(n) && n >= 1 && n <= PEER.maxMember;
}
function checkTo(to) {
  if (to === "all" || to === "leader" || isMemberNumber(to)) return to;
  throw new RangeError("Spaces: send to 'all', 'leader' or a member's n (1 to 253).");
}
function checkBinaryTo(to) {
  if (to === "rules") return to;
  if (to === "all" || to === "leader" || isMemberNumber(to)) return to;
  throw new RangeError("Spaces: send bytes to 'all', 'leader', 'rules' or a member's n (1 to 253).");
}
function peerOf(to) {
  if (to === "all") return PEER.all;
  if (to === "leader") return PEER.leader;
  return to === "rules" ? PEER.rules : to;
}
function checkChannel(channel) {
  if (typeof channel === "number" && Number.isInteger(channel) && channel >= 0 && channel <= 255) return channel;
  throw new RangeError("Spaces: a channel is a whole number from 0 to 255.");
}
function codePoints(s) {
  return s.replace(/[\uD800-\uDBFF][\uDC00-\uDFFF]/g, "_").length;
}
function checkName(name) {
  const length = typeof name === "string" ? codePoints(name) : 0;
  if (typeof name === "string" && length >= 1 && length <= NAME_MAX) return name;
  throw new RangeError("Spaces: a name is 1 to " + NAME_MAX + " characters.");
}
function checkRole(role) {
  if (role === "participant" || role === "observer") return role;
  throw new RangeError("Spaces: a role is 'participant' or 'observer'.");
}
function jsonText(value) {
  let text;
  try {
    text = JSON.stringify(value);
  } catch (error) {
    throw new TypeError("Spaces: send JSON values: " + (error instanceof Error ? error.message : "not JSON"));
  }
  if (text === void 0) throw new TypeError("Spaces: send JSON values, not " + typeof value + ".");
  return text;
}
function asJson(value) {
  return JSON.parse(jsonText(value));
}
function utf8Length(text) {
  return encoder.encode(text).length;
}
function toBytes(bytes) {
  if (bytes instanceof Uint8Array) return bytes;
  if (ArrayBuffer.isView(bytes)) return new Uint8Array(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  if (bytes instanceof ArrayBuffer || Object.prototype.toString.call(bytes) === "[object ArrayBuffer]") {
    return new Uint8Array(bytes);
  }
  throw new TypeError("Spaces: send bytes as a Uint8Array, another typed array, or an ArrayBuffer.");
}

// web/spaces/emitter.ts
var Emitter = class {
  #lists = {};
  on(name, listener) {
    if (typeof listener !== "function") throw new TypeError("Spaces: a listener must be a function.");
    this.#lists[name] = [...this.#lists[name] ?? [], listener];
    return () => {
      const list = this.#lists[name];
      if (list) this.#lists[name] = list.filter((fn) => fn !== listener);
    };
  }
  emit(name, ...args) {
    for (const fn of this.#lists[name] ?? []) {
      try {
        fn(...args);
      } catch (error) {
        report2(error);
      }
    }
  }
  /** Forgets every listener: the space has ended. */
  clear() {
    this.#lists = {};
  }
};

// web/spaces/read.ts
function whole(value) {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0 ? value : null;
}
function readMemberInfo(value) {
  const m = record(value);
  if (!m || typeof m.id !== "string" || !isMemberNumber(m.n) || typeof m.name !== "string") return null;
  if (m.role !== "participant" && m.role !== "observer") return null;
  const kind = m.kind === "agent" ? "agent" : "person";
  return { id: m.id, n: m.n, name: m.name, role: m.role, kind };
}
function readMember(value) {
  const info2 = readMemberInfo(value), m = record(value);
  if (!info2 || !m) return null;
  return { ...info2, connected: m.connected === true, away: m.away === true };
}
function readMembers(value) {
  if (!Array.isArray(value)) return null;
  const out = [];
  for (const item of value) {
    const member = readMember(item);
    if (member) out.push(member);
  }
  return out;
}
function readLimits(value) {
  const l = record(value);
  const pick = (name) => {
    const v = l?.[name];
    return typeof v === "number" && v > 0 ? v : DEFAULT_LIMITS[name];
  };
  return {
    jsonBytes: pick("jsonBytes"),
    binaryBytes: pick("binaryBytes"),
    messagesPerSecond: pick("messagesPerSecond")
  };
}
function readRules(value) {
  const id = typeof value === "string" ? value : record(value)?.id;
  return { id: typeof id === "string" ? id : null };
}
function readHello(value) {
  const r = record(value);
  if (!r || r.protocol !== PROTOCOL) return null;
  const member = readMemberInfo(r.member), ack = whole(r.ack);
  if (!member || typeof r.resume !== "string" || !r.resume || ack === null || !Array.isArray(r.features)) return null;
  return {
    features: r.features.filter((f) => typeof f === "string"),
    member,
    resume: r.resume,
    ack,
    leader: isMemberNumber(r.leader) ? r.leader : null,
    rules: readRules(r.rules),
    limits: readLimits(r.limits),
    time: typeof r.time === "number" && Number.isFinite(r.time) ? r.time : Date.now()
  };
}

// web/spaces/frame.ts
var STATUSES = ["connecting", "connected", "reconnecting", "disconnected"];
function parentOrigin() {
  const first = env2.location()?.ancestorOrigins?.[0];
  return first && first !== "null" ? first : "*";
}
function joinViaParent() {
  const win = env2.window(), parent = win?.parent, Channel = env2.MessageChannel();
  if (!win || !parent || parent === win || !Channel) {
    return Promise.reject(new SpaceError("invalid", "Spaces: via 'parent' is for a page in a frame."));
  }
  const doc = randomHex(8), target = parentOrigin();
  return new Promise((resolve) => {
    const ports = [];
    let done = false;
    const ask = () => {
      if (done) return;
      const { port1, port2 } = new Channel();
      ports.push(port1);
      port1.onmessage = (event) => {
        const m = record(event.data);
        if (done || m?.t !== "welcome") return;
        const space = BridgedSpace.from(port1, m.space);
        if (!space) return;
        done = true;
        for (const p of ports) if (p !== port1) p.close();
        win.removeEventListener?.("message", onReady);
        resolve(space);
      };
      parent.postMessage({ [BRIDGE.key]: "hello", version: BRIDGE.version, doc }, target, [port2]);
    };
    const onReady = (event) => {
      if (event.source === parent && record(event.data)?.[BRIDGE.key] === "ready") ask();
    };
    win.addEventListener?.("message", onReady);
    ask();
  });
}
var FrameLane = class {
  stats = { framesIn: 0, framesOut: 0, bytesIn: 0, bytesOut: 0, dropped: 0 };
  #listeners = [];
  #batch = [];
  #space;
  constructor(space) {
    this.#space = space;
  }
  send(to, channel, bytes) {
    this.#put(to, channel, bytes, true);
  }
  stream(to, channel, bytes) {
    this.#put(to, channel, bytes, false);
  }
  flush() {
    this.#space.post({ t: "flush" });
  }
  /** Posts the messages of this task, if any: before anything else goes to the parent. */
  drain() {
    if (!this.#batch.length) return null;
    const messages2 = this.#batch;
    this.#batch = [];
    this.stats.framesOut++;
    return { t: "binary", messages: messages2 };
  }
  on(event, listener) {
    if (event !== "message") throw new RangeError("Spaces: the binary lane's one event is 'message'.");
    this.#listeners = [...this.#listeners, listener];
    return () => {
      this.#listeners = this.#listeners.filter((fn) => fn !== listener);
    };
  }
  receive(from, channel, bytes, reliable) {
    this.stats.framesIn++;
    this.stats.bytesIn += bytes.length;
    for (const fn of this.#listeners) {
      try {
        fn(from, channel, bytes, reliable);
      } catch (error) {
        report2(error);
      }
    }
  }
  end() {
    this.#listeners = [];
  }
  #put(to, channel, bytes, reliable) {
    const target = checkBinaryTo(to), ch = checkChannel(channel), b = toBytes(bytes), max = this.#space.limits.binaryBytes;
    if (b.length > max) throw new RangeError("Spaces: " + b.length + " bytes is over the space limit of " + max + ".");
    this.stats.bytesOut += b.length;
    if (!this.#batch.length) queueMicrotask(() => this.#space.post(null));
    this.#batch.push({ to: target, channel: ch, bytes: b.slice(), reliable });
  }
};
var BridgedSpace = class _BridgedSpace {
  id;
  member;
  members;
  state;
  leader;
  rules;
  local;
  status;
  features;
  limits;
  #port;
  #events = new Emitter();
  #calls = /* @__PURE__ */ new Map();
  #lane = null;
  #next = 1;
  #ended = false;
  /** A space from the parent's welcome, or null when the welcome is not one. */
  static from(port, value) {
    const s = record(value), member = readMemberInfo(s?.member);
    if (!s || !member || typeof s.id !== "string") return null;
    return new _BridgedSpace(port, s, member);
  }
  constructor(port, s, member) {
    this.#port = port;
    this.id = s.id;
    this.member = member;
    this.members = readMembers(s.members) ?? [];
    this.state = s.state ?? null;
    this.leader = isMemberNumber(s.leader) ? s.leader : null;
    this.rules = readRules(s.rules);
    this.local = s.local === true;
    this.status = typeof s.status === "string" && STATUSES.includes(s.status) ? s.status : "connected";
    const features = Array.isArray(s.features) ? s.features : [];
    this.features = features.filter((f) => typeof f === "string");
    this.limits = readLimits(s.limits);
    if (s.binary === true) {
      this.#lane = new FrameLane(this);
      Object.defineProperty(this, "binary", { value: this.#lane, enumerable: true });
    }
    port.onmessage = (event) => this.#message(event.data);
  }
  on(event, listener) {
    return this.#events.on(event, listener);
  }
  act(action) {
    const text = jsonText(action);
    this.#fits(actMessage(999999999, text));
    this.post({ t: "act", action: JSON.parse(text) });
  }
  send(to, channel, data) {
    const target = checkTo(to), ch = checkChannel(channel), text = jsonText(data);
    this.#fits(sendMessage(target, ch, text));
    this.post({ t: "send", to: target, channel: ch, data: JSON.parse(text) });
  }
  async resync() {
    const r = record(await this.#call("resync"));
    return {
      tick: whole(r?.tick) ?? 0,
      ack: whole(r?.ack) ?? 0,
      members: readMembers(r?.members) ?? this.members,
      state: asJson(r?.state ?? null)
    };
  }
  async time() {
    const r = record(await this.#call("time"));
    return { time: typeof r?.time === "number" ? r.time : env2.now(), rtt: typeof r?.rtt === "number" ? r.rtt : 0 };
  }
  /**
   * The frame's view ends at once, as a page that is going away can't wait; the parent keeps its place, closes the
   * port, and holds what comes for the frame's next page.
   */
  leave() {
    if (!this.#ended) {
      this.post({ t: "call", id: this.#next++, method: "leave" });
      this.#end("left", "This page left the space; the page around it stays.", 0, false);
    }
    return Promise.resolve();
  }
  /** Only the page that holds the connection hands its place over, or proves it: a frame never holds a credential. */
  handover() {
    return Promise.reject(new SpaceError("forbidden", "Spaces: a framed page doesn't hand over its parent's place."));
  }
  proof() {
    return Promise.reject(new SpaceError("forbidden", "Spaces: a framed page doesn't prove its parent's place."));
  }
  /** To the parent, while the bridge lasts: the binary messages sent before it first. null: only those. */
  post(message) {
    if (this.#ended) return;
    const binary = this.#lane?.drain();
    if (binary) this.#port.postMessage(binary);
    if (message) this.#port.postMessage(message);
  }
  #fits(message) {
    const size = utf8Length(message);
    if (size > this.limits.jsonBytes) {
      throw new RangeError("Spaces: " + size + " bytes is over the space limit of " + this.limits.jsonBytes + ".");
    }
  }
  #call(method) {
    if (this.#ended) return Promise.reject(new SpaceError("ended", "Spaces: this space has ended."));
    const id = this.#next++;
    return new Promise((resolve, reject) => {
      this.#calls.set(id, { resolve, reject });
      this.post({ t: "call", id, method });
    });
  }
  #message(data) {
    const m = record(data);
    if (!m || this.#ended) return;
    switch (m.t) {
      case "state": {
        this.state = m.state ?? null;
        const u = record(m.update), delta = u && "delta" in u ? { delta: u.delta ?? null } : {};
        const update = { tick: whole(u?.tick) ?? 0, ack: whole(u?.ack) ?? 0, ...delta };
        this.#events.emit("state", this.state, update);
        break;
      }
      case "members": {
        const members2 = readMembers(m.members);
        if (members2) {
          this.members = members2;
          this.#events.emit("members", members2);
        }
        break;
      }
      case "leader":
        if (isMemberNumber(m.leader) || m.leader === null) {
          this.leader = m.leader;
          this.#events.emit("leader", m.leader);
        }
        break;
      case "message":
        if ((isMemberNumber(m.from) || m.from === "rules") && typeof m.channel === "number") {
          this.#events.emit("message", m.from, m.channel, m.data ?? null);
        }
        break;
      case "rejected": {
        const r = record(m.rejection), seq = whole(r?.seq);
        if (!r || seq === null || typeof r.code !== "string" || !REJECT_CODES.includes(r.code)) break;
        this.#events.emit("rejected", {
          seq,
          code: r.code,
          message: typeof r.message === "string" ? r.message : "",
          ..."action" in r ? { action: r.action ?? null } : {}
        });
        break;
      }
      case "binary": {
        const from = isMemberNumber(m.from) || m.from === "rules" || m.from === "skalet" ? m.from : null;
        if (from !== null && typeof m.channel === "number" && m.bytes instanceof Uint8Array) {
          this.#lane?.receive(from, m.channel, m.bytes, m.reliable !== false);
        }
        break;
      }
      case "status":
        if (typeof m.status === "string" && STATUSES.includes(m.status) && m.status !== this.status) {
          this.status = m.status;
          this.#events.emit("status", this.status);
        }
        break;
      case "reply": {
        const id = typeof m.id === "number" ? m.id : -1, call2 = this.#calls.get(id);
        if (!call2) break;
        this.#calls.delete(id);
        const e = record(m.error);
        if (e) {
          const message = typeof e.message === "string" ? e.message : "Spaces: that failed.";
          call2.reject(new SpaceError(typeof e.code === "string" ? e.code : "error", message));
        } else call2.resolve(m.value);
        break;
      }
      case "closed": {
        const c = record(m.closed);
        const reason = typeof c?.reason === "string" ? c.reason : "closed";
        this.#end(reason, typeof c?.message === "string" ? c.message : "", whole(c?.code) ?? 0);
        break;
      }
      case "end":
        this.#end("detached", "The page ended the bridge.", 0);
        break;
      default:
        break;
    }
  }
  /** The end of the frame's view; close: of the port too, but after a leave, which the parent's end still reads. */
  #end(reason, message, code, close = true) {
    if (this.#ended) return;
    this.#ended = true;
    this.#lane?.end();
    for (const call2 of this.#calls.values()) call2.reject(new SpaceError("ended", "Spaces: this space has ended."));
    this.#calls.clear();
    if (close) this.#port.close();
    if (this.status !== "disconnected") {
      this.status = "disconnected";
      this.#events.emit("status", "disconnected");
    }
    this.#events.emit("closed", { reason, message, code });
    this.#events.clear();
  }
};

// web/spaces/link.ts
function parseLink(href) {
  const at = href.indexOf("#");
  const params = new URLSearchParams(at >= 0 ? href.slice(at + 1) : "");
  const space = params.get("skalet.space");
  if (space !== null && !SPACE_ID.test(space)) throw new RangeError("Spaces: this link has no valid space in it.");
  const text = (name) => {
    const value = params.get(name);
    return value ? value : null;
  };
  return { space, invite: text("skalet.invite"), ticket: text("skalet.ticket"), href };
}
function origin(link) {
  const loc = env2.location();
  if (loc && loc.host && (loc.protocol === "http:" || loc.protocol === "https:")) return loc;
  try {
    const url = new URL(link);
    if (url.protocol === "http:" || url.protocol === "https:") return url;
  } catch {
  }
  throw new RangeError("Spaces: no page origin to connect to.");
}
function socketUrl(link) {
  const o = origin(link);
  return (o.protocol === "https:" ? "wss://" : "ws://") + o.host + PATH;
}
function httpUrl(path, link) {
  if (env2.location()?.host) return path;
  const o = origin(link);
  return o.protocol + "//" + o.host + path;
}
var key = (space) => "skalet.space." + space;
function loadToken(space) {
  try {
    return env2.storage()?.getItem(key(space)) ?? null;
  } catch {
    return null;
  }
}
function saveToken(space, token) {
  try {
    env2.storage()?.setItem(key(space), token);
  } catch {
  }
}
function clearToken(space) {
  try {
    env2.storage()?.removeItem(key(space));
  } catch {
  }
}

// web/spaces/http.ts
function word(status) {
  if (status === 400) return "invalid-params";
  if (status === 401 || status === 403) return "forbidden";
  if (status === 404 || status === 410) return "closed";
  if (status === 409) return "full";
  if (status === 413) return "too-big";
  if (status === 429) return "rate";
  return "unavailable";
}
async function call(url, init) {
  const fetch = env2.fetch();
  if (!fetch) throw new SpaceError("connection", "Spaces: this page has no fetch.");
  let response;
  try {
    response = await fetch(url, { ...init, credentials: "same-origin" });
  } catch (error) {
    const why = error instanceof Error ? error.message : "no answer";
    throw new SpaceError("connection", "Spaces: Skalet could not be reached: " + why);
  }
  const text = await response.text();
  let value = null;
  try {
    value = text ? JSON.parse(text) : null;
  } catch {
    value = null;
  }
  if (!response.ok) {
    const e = record(value)?.error, detail = typeof e === "string" ? e : record(e)?.message;
    const message = typeof detail === "string" && detail ? detail : "Spaces: Skalet answered " + response.status + ".";
    throw new SpaceError(word(response.status), message);
  }
  return value;
}
async function open(options) {
  if (!record(options) || typeof options.listener !== "string" || !options.listener) {
    throw new TypeError("Spaces: open() needs the listener the space is for.");
  }
  const o = options;
  const body = {
    rules: o.rules ?? null,
    listener: o.listener,
    ...o.config !== void 0 ? { config: o.config } : {},
    ...o.members !== void 0 ? { members: o.members } : {},
    ...o.code !== void 0 ? { code: o.code } : {},
    ...o.binary !== void 0 ? { binary: o.binary } : {},
    ...o.graceSeconds !== void 0 ? { graceSeconds: o.graceSeconds } : {}
  };
  const r = record(
    await call(httpUrl(PATH, env2.location()?.href ?? ""), {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(body)
    })
  );
  if (!r || typeof r.space !== "string" || !SPACE_ID.test(r.space) || typeof r.link !== "string") {
    throw new SpaceError("protocol", "Spaces: Skalet sent an answer this SDK cannot read.");
  }
  return { space: r.space, link: r.link, ...typeof r.code === "string" ? { code: r.code } : {} };
}
async function info(options = {}) {
  const link = parseLink(options.link ?? env2.location()?.href ?? "");
  if (!link.space) throw new SpaceError("invalid", "Spaces: this address names no space.");
  const credential = loadToken(link.space) ?? link.invite ?? link.ticket;
  if (!credential) throw new SpaceError("invalid", "Spaces: this page holds no credential for that space.");
  const r = record(
    await call(httpUrl(PATH + "/" + link.space, link.href), {
      method: "GET",
      headers: { authorization: "Bearer " + credential }
    })
  );
  if (!r || typeof r.space !== "string") {
    throw new SpaceError("protocol", "Spaces: Skalet sent an answer this SDK cannot read.");
  }
  return {
    space: r.space,
    rules: readRules(r.rules),
    members: readMembers(r.members) ?? [],
    ...typeof r.listener === "string" ? { listener: r.listener } : {},
    ...typeof r.code === "string" ? { code: r.code } : {}
  };
}

// web/spaces/lane.ts
var FRAME_BYTES = 65536;
var HIGH_WATER = 16384;
var Batch = class {
  buf = new Uint8Array(2048);
  pos = 0;
  count = 0;
  put(channel, peer, payload, unreliable) {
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
      b[p++] = v % 128 | 128;
      v = Math.floor(v / 128);
    }
    b[p++] = v;
    b.set(payload, p);
    this.pos = p + payload.length;
    this.count++;
  }
  reset() {
    this.pos = 0;
    this.count = 0;
    if (this.buf.length > FRAME_BYTES) this.buf = new Uint8Array(2048);
  }
};
function* messages(b, start, end) {
  let q = start;
  while (q + 3 <= end) {
    const channel = b[q], peer = b[q + 1];
    q += 2;
    let lenflags = 0, mul = 1, i = 0;
    for (; ; ) {
      if (q >= end || i++ === 6) return;
      const c = b[q++];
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
function fromPeer(peer) {
  if (peer === PEER.rules) return "rules";
  if (peer === PEER.skalet) return "skalet";
  return peer <= PEER.maxMember ? peer : null;
}
function frameOf(b, start, end) {
  const f = new Uint8Array(1 + end - start);
  f.set(b.subarray(start, end), 1);
  return f;
}
var Lane = class {
  stats = { framesIn: 0, framesOut: 0, bytesIn: 0, bytesOut: 0, dropped: 0 };
  #sink;
  #rel = new Batch();
  #un = new Batch();
  #listeners = [];
  #queued = false;
  #ended = false;
  #flushNow = () => this.flush();
  constructor(sink) {
    this.#sink = sink;
  }
  send(to, channel, bytes) {
    this.#put(to, channel, bytes, false);
  }
  stream(to, channel, bytes) {
    this.#put(to, channel, bytes, true);
  }
  on(event, listener) {
    if (event !== "message") throw new RangeError("Spaces: the binary lane's one event is 'message'.");
    if (typeof listener !== "function") throw new TypeError("Spaces: a listener must be a function.");
    this.#listeners = [...this.#listeners, listener];
    return () => {
      this.#listeners = this.#listeners.filter((fn) => fn !== listener);
    };
  }
  flush() {
    this.#queued = false;
    const sink = this.#sink, rel = this.#rel, un = this.#un;
    if (!rel.count && !un.count) return;
    if (!sink.online()) {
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
  receive(frame) {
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
          report2(error);
        }
      }
      if (this.#ended) return;
    }
  }
  /** The space is over: nothing more is sent or heard. */
  end() {
    this.#ended = true;
    this.#listeners = [];
    this.#rel.reset();
    this.#un.reset();
  }
  #put(to, channel, bytes, unreliable) {
    const peer = peerOf(checkBinaryTo(to)), ch = checkChannel(channel), b = toBytes(bytes), sink = this.#sink;
    const max = sink.maxPayload();
    if (b.length > max) throw new RangeError("Spaces: " + b.length + " bytes is over the space limit of " + max + ".");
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
  #out(f) {
    this.stats.framesOut++;
    this.stats.bytesOut += f.length;
    this.#sink.frame(f);
  }
  // A big batch goes as several frames, cut between messages: no frame is much bigger than its biggest message.
  #split(batch) {
    let start = 0, last = 0;
    for (const m of messages(batch.buf, 0, batch.pos)) {
      if (m.end - start + 1 > FRAME_BYTES && last > start) {
        this.#out(frameOf(batch.buf, start, last));
        start = last;
      }
      last = m.end;
    }
    if (last > start) this.#out(frameOf(batch.buf, start, last));
  }
};

// web/spaces/shared-state.ts
var STATE_CHARS = 4096;
var MAX_STATE_CHARS = 65536;
var BOUNDS = { depth: 8, values: 256, string: 2048, key: 128 };
var STATE_REJECTED = "Send a compact JSON state.";
function boundedJson(value, depth = 0, budget = { remaining: BOUNDS.values }) {
  if (depth > BOUNDS.depth || --budget.remaining < 0) return false;
  if (typeof value === "string") return value.length <= BOUNDS.string;
  if (value === null || typeof value === "boolean") return true;
  if (typeof value === "number") return Number.isFinite(value);
  if (typeof value !== "object") return false;
  if (Array.isArray(value)) {
    if (value.length > budget.remaining) return false;
    for (let index = 0; index < value.length; index++) {
      if (!(index in value) || !boundedJson(value[index], depth + 1, budget)) return false;
    }
    return true;
  }
  const proto = Object.getPrototypeOf(value);
  if (proto !== Object.prototype && proto !== null) return false;
  for (const key2 of Object.keys(value)) {
    if (key2.length > BOUNDS.key || !boundedJson(value[key2], depth + 1, budget)) {
      return false;
    }
  }
  return true;
}
function stateChars(value) {
  if (value === void 0) return STATE_CHARS;
  if (typeof value === "number" && Number.isInteger(value) && value >= 1 && value <= MAX_STATE_CHARS) return value;
  throw new RangeError("Spaces: stateChars is a whole number from 1 to " + MAX_STATE_CHARS + ".");
}
var SharedState = class {
  #chars;
  /** Participants in join order, and the value each has set. */
  #order = [];
  #values = /* @__PURE__ */ new Map();
  #changed = false;
  constructor(chars = STATE_CHARS) {
    this.#chars = chars;
  }
  /** A participant joined: its value, once it sets one, takes its place in the order. */
  join(member) {
    if (!this.#order.includes(member)) this.#order.push(member);
  }
  /** A participant left for good: its value goes. */
  leave(member) {
    const at = this.#order.indexOf(member);
    if (at >= 0) this.#order.splice(at, 1);
    if (this.#values.delete(member)) this.#changed = true;
  }
  /** member's new value: null when taken, else the rejection's message. */
  act(member, value) {
    if (!this.#order.includes(member)) return STATE_REJECTED;
    if (!boundedJson(value)) return STATE_REJECTED;
    const text = JSON.stringify(value);
    if (text.length > this.#chars) return STATE_REJECTED;
    this.#values.set(member, JSON.parse(text));
    this.#changed = true;
    return null;
  }
  /** Whether the state changed since the last tick. */
  tick() {
    const changed = this.#changed;
    this.#changed = false;
    return changed;
  }
  /** The state: a fresh object, keyed by member id in join order. */
  snapshot() {
    const out = {};
    for (const member of this.#order) {
      const value = this.#values.get(member);
      if (value !== void 0) out[member] = JSON.parse(JSON.stringify(value));
    }
    return out;
  }
};

// web/spaces/local.ts
var ME = 1;
var RULES_REFUSED = `Spaces: a local space's rules are null or '${SHARED_STATE}'.`;
var NO_RULES = "This space has no rules to act on.";
var LocalSpace = class {
  id = randomHex(6);
  local = true;
  member;
  members;
  state;
  leader = ME;
  rules;
  status = "connected";
  features = [FEATURE.members, FEATURE.state, FEATURE.bin, FEATURE.leader, FEATURE.time];
  limits = DEFAULT_LIMITS;
  binary;
  #events = new Emitter();
  #shared;
  #seq = 0;
  #ack = 0;
  #tick = 0;
  #publishing = false;
  #ended = false;
  constructor(options) {
    const rules = options.rules ?? null;
    if (rules !== null && rules !== SHARED_STATE) {
      throw new RangeError(RULES_REFUSED);
    }
    const chars = stateChars(options.stateChars);
    const name = checkName(options.name ?? DEFAULT_NAME);
    this.member = { id: crypto.randomUUID(), n: ME, name, role: "participant", kind: "person" };
    this.members = [{ ...this.member, connected: true, away: false }];
    this.rules = { id: rules };
    this.#shared = rules ? new SharedState(chars) : null;
    this.#shared?.join(this.member.id);
    this.state = this.#shared ? this.#shared.snapshot() : null;
    this.binary = new Lane(this.#loopback());
  }
  on(event, listener) {
    return this.#events.on(event, listener);
  }
  act(action) {
    const text = jsonText(action), seq = this.#seq + 1;
    this.#fits(actMessage(seq, text));
    if (this.#ended) return;
    this.#seq = seq;
    const value = JSON.parse(text);
    queueMicrotask(() => {
      if (this.#ended) return;
      const shared = this.#shared;
      if (!shared) {
        this.#events.emit("rejected", { seq, code: "forbidden", message: NO_RULES, action: value });
        return;
      }
      this.#ack = seq;
      const why = shared.act(this.member.id, value);
      if (!why) {
        this.#publishSoon();
        return;
      }
      this.#events.emit("rejected", { seq, code: "invalid-action", message: why, action: value });
      this.#events.emit("state", this.state, { tick: this.#tick, ack: this.#ack });
    });
  }
  send(to, channel, data) {
    const target = checkTo(to), ch = checkChannel(channel), text = jsonText(data);
    this.#fits(sendMessage(target, ch, text));
    if (this.#ended || target !== "leader" && target !== ME) return;
    queueMicrotask(() => {
      if (!this.#ended) this.#events.emit("message", ME, ch, JSON.parse(text));
    });
  }
  resync() {
    if (this.#ended) return Promise.reject(new SpaceError("ended", "Spaces: this space has ended."));
    const snapshot = { tick: this.#tick, ack: this.#ack, members: this.members, state: asJson(this.state) };
    queueMicrotask(() => {
      if (!this.#ended) this.#events.emit("state", this.state, { tick: this.#tick, ack: this.#ack });
    });
    return Promise.resolve(snapshot);
  }
  time() {
    if (this.#ended) return Promise.reject(new SpaceError("ended", "Spaces: this space has ended."));
    return Promise.resolve({ time: env2.now(), rtt: 0 });
  }
  handover() {
    return Promise.reject(new SpaceError("unsupported", "Spaces: a space on this page alone hands nothing over."));
  }
  proof() {
    return Promise.reject(new SpaceError("unsupported", "Spaces: a space on this page alone proves nothing."));
  }
  leave() {
    if (!this.#ended) {
      this.#ended = true;
      this.binary.end();
      this.status = "disconnected";
      this.#events.emit("status", "disconnected");
      this.#events.emit("closed", { reason: "left", message: "This member left.", code: 0 });
      this.#events.clear();
    }
    return Promise.resolve();
  }
  #fits(message) {
    const size = utf8Length(message);
    if (size > this.limits.jsonBytes) {
      throw new RangeError("Spaces: " + size + " bytes is over the space limit of " + this.limits.jsonBytes + ".");
    }
  }
  /** shared-state-v1 publishes on the next tick: acts in one task make one state. */
  #publishSoon() {
    if (this.#publishing) return;
    this.#publishing = true;
    setTimeout(() => {
      this.#publishing = false;
      if (this.#ended || !this.#shared?.tick()) return;
      this.#tick++;
      this.state = this.#shared.snapshot();
      this.#events.emit("state", this.state, { tick: this.#tick, ack: this.#ack });
    }, 0);
  }
  /** The binary lane's loopback: messages to the leader or to 1 come back from 1. */
  #loopback() {
    return {
      online: () => !this.#ended,
      buffered: () => 0,
      maxPayload: () => this.limits.binaryBytes,
      frame: (frame) => {
        const back = [];
        let size = 1;
        for (const m of messages(frame, 1, frame.length)) {
          if (m.peer !== PEER.leader && m.peer !== ME) continue;
          const head = m.start - lengthBytes(m.end - m.start, m.unreliable) - 2;
          back.push([head, m.end]);
          size += m.end - head;
        }
        if (!back.length) return;
        const out = new Uint8Array(size);
        let at = 1;
        for (const [head, end] of back) {
          out.set(frame.subarray(head, end), at);
          out[at + 1] = ME;
          at += end - head;
        }
        queueMicrotask(() => {
          if (!this.#ended) this.binary.receive(out);
        });
      },
      hold: () => false
    };
  }
};
function lengthBytes(len, unreliable) {
  let v = len * 2 + (unreliable ? 1 : 0), n = 1;
  while (v >= 128) {
    v = Math.floor(v / 128);
    n++;
  }
  return n;
}

// web/spaces/clock.ts
var SpaceClock = class {
  #sample = { at: 0, time: 0, rtt: 0 };
  /** Skalet's time, in the answer to a request that left at sent (by env.clock()). */
  heard(time, sent) {
    const now = env2.clock(), rtt = Math.max(0, now - sent);
    this.#sample = { at: now, time: time + rtt / 2, rtt };
  }
  now() {
    const s = this.#sample;
    return { time: s.time + (env2.clock() - s.at), rtt: s.rtt };
  }
};

// web/spaces/outbox.ts
var OFFLINE_BYTES = 1 << 20;
function toOf(peer) {
  if (peer === PEER.all) return "all";
  if (peer === PEER.leader) return "leader";
  return peer === PEER.rules ? "rules" : peer;
}
var Outbox = class {
  #sent = [];
  #waiting = [];
  #bytes = 0;
  /** An act went on the live link: it is kept until Skalet acks it. */
  sent(seq, text, size, action) {
    this.#sent.push({ seq, text, size, action });
  }
  /** While the link is down: keeps what was sent, or says there is no room. */
  hold(w) {
    if (this.#bytes + w.size > OFFLINE_BYTES) return false;
    this.#waiting.push(w);
    this.#bytes += w.size;
    return true;
  }
  /** Skalet has every act up to ack. */
  settle(ack) {
    if (this.#sent.length) this.#sent = this.#sent.filter((s) => s.seq > ack);
  }
  /** A rejected act: its action's text, no longer waited for. */
  take(seq) {
    const at = this.#sent.findIndex((s) => s.seq === seq);
    return at >= 0 ? this.#sent.splice(at, 1)[0]?.action : void 0;
  }
  /** The link dropped: acts Skalet may not have had wait again, before anything sent from now on. */
  lost() {
    const again = this.#sent.map((s) => ({ text: s.text, size: s.size, seq: s.seq, action: s.action }));
    this.#sent = [];
    this.#waiting = [...again, ...this.#waiting];
    this.#bytes += again.reduce((n, w) => n + w.size, 0);
  }
  /** The link is back: what waited, in order, without the acts Skalet already has. */
  drain(ack) {
    const waiting = this.#waiting.filter((w) => !("seq" in w) || w.seq === void 0 || w.seq > ack);
    this.#waiting = [];
    this.#bytes = 0;
    return waiting;
  }
  clear() {
    this.#sent = [];
    this.#waiting = [];
    this.#bytes = 0;
  }
};

// web/spaces/hello.ts
var ASKED = [FEATURE.members, FEATURE.state, FEATURE.leader, FEATURE.time, FEATURE.handover, FEATURE.proof];
function linkCredential(link, o) {
  if (link.ticket) return { ticket: link.ticket };
  if (!link.invite) return null;
  return { invite: link.invite, name: checkName(o.name ?? DEFAULT_NAME), role: checkRole(o.role ?? "participant") };
}
function helloParams(space, credential, o) {
  const features = [.../* @__PURE__ */ new Set([...ASKED, ...o.binary ? [FEATURE.bin] : [], ...o.features ?? []])];
  return {
    protocol: PROTOCOL,
    space,
    credential,
    features,
    client: { name: CLIENT.name, version: CLIENT.version },
    ...o.expect ? { expect: { rules: o.expect.rules } } : {}
  };
}

// web/spaces/socket.ts
var ANSWER_MS = 5e3;
var GAVE_UP = 4e3;
var Socket = class {
  ws;
  /** When the socket last heard anything, by env.clock(). */
  lastRx;
  #next = 1;
  #closed = false;
  #pending = /* @__PURE__ */ new Map();
  #on;
  constructor(url, binary, WS, on) {
    this.#on = on;
    this.lastRx = env2.clock();
    const ws = new WS(url, binary ? [SUBPROTOCOL.bin, SUBPROTOCOL.json] : [SUBPROTOCOL.json]);
    this.ws = ws;
    ws.binaryType = "arraybuffer";
    ws.onopen = () => {
      if (!this.#closed) on.open(this);
    };
    ws.onmessage = (event) => {
      if (this.#closed) return;
      this.lastRx = env2.clock();
      const data = event.data;
      if (typeof data === "string") this.#text(data);
      else if (data instanceof Uint8Array) on.binary(this, data);
      else if (data instanceof ArrayBuffer || Object.prototype.toString.call(data) === "[object ArrayBuffer]") {
        on.binary(this, new Uint8Array(data));
      }
    };
    ws.onclose = (event) => this.#gone(event.code ?? 1006, event.reason ?? "");
    ws.onerror = () => {
    };
  }
  /** The server picked the binary subprotocol. */
  get binary() {
    return this.ws.protocol === SUBPROTOCOL.bin;
  }
  get closed() {
    return this.#closed;
  }
  send(data) {
    if (this.#closed) return;
    try {
      this.ws.send(data);
    } catch {
    }
  }
  /** A request whose answer done takes at once, before any message after it is handled. */
  call(method, params, done) {
    if (this.#closed) {
      done(new SpaceError("connection", "Spaces: the connection is closed."), null);
      return;
    }
    const id = this.#next++, sent = env2.clock();
    const timer = setTimeout(() => {
      if (this.#pending.has(id) && this.lastRx <= sent) this.close(GAVE_UP, "Skalet stopped answering.");
    }, ANSWER_MS);
    unref(timer);
    this.#pending.set(id, { done, timer });
    this.send(request(id, method, params));
  }
  request(method, params) {
    return new Promise((resolve, reject) => {
      this.call(method, params, (error, result) => {
        if (error) reject(error);
        else resolve(result);
      });
    });
  }
  /** Closes the socket from this side, at once: the space hears it as closed with code. */
  close(code, reason) {
    if (this.#closed) return;
    try {
      this.ws.close(code === 1e3 || code >= 3e3 && code <= 4999 ? code : 1e3, reason);
    } catch {
    }
    this.#gone(code, reason);
  }
  #text(text) {
    const m = parse(text);
    if (!m) return;
    if (m.kind === "notification") {
      this.#on.notification(this, m.method, m.params);
      return;
    }
    const p = this.#pending.get(m.id);
    if (!p) return;
    this.#pending.delete(m.id);
    clearTimeout(p.timer);
    if (m.kind === "result") p.done(null, m.result);
    else p.done(m.error, null);
  }
  #gone(code, reason) {
    if (this.#closed) return;
    this.#closed = true;
    const ws = this.ws;
    ws.onopen = ws.onmessage = ws.onclose = null;
    const pending = [...this.#pending.values()];
    this.#pending.clear();
    for (const p of pending) {
      clearTimeout(p.timer);
      p.done(new SpaceError("connection", "Spaces: the connection closed (" + code + ")."), null);
    }
    this.#on.closed(this, code, reason);
  }
};

// web/spaces/remote.ts
var HELLO_MS = 1e4;
var RemoteSpace = class _RemoteSpace {
  id;
  local = false;
  member = { id: "", n: 1, name: "", role: "participant", kind: "person" };
  members = [];
  state = null;
  leader = null;
  rules = { id: null };
  status = "connecting";
  features = [];
  limits = DEFAULT_LIMITS;
  #events = new Emitter();
  #options;
  #WS;
  #url;
  #socket = null;
  #lane = null;
  #token = null;
  #seq = 0;
  #ack = 0;
  #tick = 0;
  #outbox = new Outbox();
  #attempt = 0;
  #lastCode = 0;
  #retry = null;
  #note = null;
  #clock = new SpaceClock();
  #unwake = null;
  #ended = false;
  #first = null;
  constructor(link, options) {
    this.#options = options;
    this.id = link.space ?? "";
    const WS = options.WebSocket ?? env2.WebSocket();
    if (!WS) throw new SpaceError("connection", "Spaces: this page has no WebSocket.");
    this.#WS = WS;
    this.#url = socketUrl(link.href);
  }
  /** Joins the space a link names: with this page's resume token where it has one, else the link's credential. */
  static async join(link, options) {
    const space = new _RemoteSpace(link, options);
    const first = new Promise((resolve, reject) => {
      space.#first = { resolve, reject };
    });
    first.catch(() => {
    });
    const stored = loadToken(space.id), given = linkCredential(link, options);
    try {
      if (stored) {
        try {
          await space.#open({ resume: stored });
        } catch (error) {
          if (!(error instanceof SpaceError) || error.rpc === void 0 || !given) throw error;
          clearToken(space.id);
          await space.#open(given);
        }
      } else if (given) await space.#open(given);
      else throw new SpaceError("invalid", "Spaces: this link has no invite or ticket, and this page holds no member.");
      await first;
    } catch (error) {
      const refused = error instanceof SpaceError && error.rpc !== void 0;
      space.#end(refused ? "refused" : "lost", error instanceof Error ? error.message : String(error), 0);
      throw error;
    }
    space.#unwake = env2.wake(() => space.#wake());
    return space;
  }
  on(event, listener) {
    return this.#events.on(event, listener);
  }
  act(action) {
    const text = jsonText(action), seq = this.#seq + 1;
    const message = actMessage(seq, text);
    const size = this.#fits(message);
    if (this.#ended) return;
    this.#seq = seq;
    if (this.#sendText(message, size, seq, text)) return;
    const rejection = { seq, code: "unavailable", message: "Spaces: too much waits to be sent." };
    queueMicrotask(() => this.#events.emit("rejected", { ...rejection, action: JSON.parse(text) }));
  }
  send(to, channel, data) {
    const message = sendMessage(checkTo(to), checkChannel(channel), jsonText(data));
    const size = this.#fits(message);
    if (!this.#ended) this.#sendText(message, size);
  }
  async resync() {
    const socket = this.#live();
    const result = record(await socket.request("space.resync"));
    if (!result) throw unreadable("resync answer");
    const tick = whole(result.tick);
    if (socket === this.#socket && tick !== null && tick >= this.#tick) {
      const ack = whole(result.ack);
      if (ack !== null) this.#settle(ack);
      this.#full(result);
    }
    return { tick: this.#tick, ack: this.#ack, members: this.members, state: this.state };
  }
  async time() {
    if (this.#ended) throw new SpaceError("ended", "Spaces: this space has ended.");
    const socket = this.#socket;
    if (socket && this.status === "connected" && this.features.includes(FEATURE.time)) {
      const t = env2.clock();
      const r = record(await socket.request("space.time", { t }));
      if (typeof r?.time !== "number" || !Number.isFinite(r.time)) throw unreadable("time");
      this.#clock.heard(r.time, typeof r.t === "number" ? r.t : t);
    }
    return this.#clock.now();
  }
  async handover() {
    const r = record(await this.#ask(FEATURE.handover, "space.handover"));
    if (typeof r?.link !== "string" || typeof r.ticket !== "string") throw unreadable("hand-over");
    return { link: r.link, ticket: r.ticket };
  }
  async proof() {
    const r = record(await this.#ask(FEATURE.proof, "space.proof"));
    if (typeof r?.proof !== "string") throw unreadable("proof");
    return r.proof;
  }
  /** A request of a feature's own, which this Skalet turned on. */
  #ask(feature, method) {
    const socket = this.#live();
    if (!this.features.includes(feature)) {
      throw new SpaceError("unsupported", "Spaces: this Skalet has no " + feature + ".");
    }
    return socket.request(method);
  }
  /**
   * space.leave, then the socket closes at once with 1000: Skalet reads the request before the close, and a page that
   * is going away can't wait for the answer.
   */
  leave() {
    if (this.#ended) return Promise.resolve();
    const socket = this.#socket;
    if (socket && this.status === "connected") {
      this.#lane?.flush();
      socket.call("space.leave", void 0, () => {
      });
    }
    this.#end("left", "This member left.", CLOSE.left);
    return Promise.resolve();
  }
  /* ---- connecting ---- */
  /** One connection, until its hello's result: then this space holds it. */
  #open(credential) {
    return new Promise((resolve, reject) => {
      let settled = false;
      const fail = (error) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        reject(error);
      };
      const handlers = {
        open: (s) => {
          const sent = env2.clock();
          s.call("space.hello", helloParams(this.id, credential, this.#options), (error, result) => {
            if (settled) return;
            if (this.#ended) {
              fail(new SpaceError("ended", "Spaces: this space has ended."));
              s.close(1e3, "ended");
              return;
            }
            const hello = error ? null : readHello(result);
            if (!hello) {
              fail(error ?? unreadable("hello result"));
              s.close(1e3, "refused");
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
          else fail(new SpaceError("connection", "Spaces: the connection closed (" + code + ") " + reason));
        }
      };
      let socket;
      try {
        socket = new Socket(this.#url, this.#options.binary === true, this.#WS, handlers);
      } catch (error) {
        const why = error instanceof Error ? error.message : "no socket";
        reject(new SpaceError("connection", "Spaces: cannot connect: " + why));
        return;
      }
      const timer = setTimeout(() => socket.close(GAVE_UP, "no hello in time"), HELLO_MS);
      unref(timer);
    });
  }
  #held(socket, hello, sent) {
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
      Object.defineProperty(this, "binary", { value: this.#lane, enumerable: true });
    }
    this.leader = this.features.includes(FEATURE.leader) ? hello.leader : null;
    const was = this.status;
    this.status = "connected";
    this.#replay();
    if (was !== "connected") this.#events.emit("status", "connected");
    if (this.leader !== before && this.leader !== null && this.members.length) this.#events.emit("leader", this.leader);
  }
  #sink() {
    return {
      online: () => this.#socket !== null && this.status === "connected",
      buffered: () => this.#socket?.ws.bufferedAmount ?? 0,
      maxPayload: () => this.limits.binaryBytes,
      frame: (bytes) => this.#socket?.send(bytes),
      hold: (peer, channel, bytes) => !this.#ended && this.#outbox.hold({ to: toOf(peer), channel, bytes, size: bytes.length })
    };
  }
  /** What waited while the link was down, now it is back: acts Skalet already has are left out. */
  #replay() {
    for (const w of this.#outbox.drain(this.#ack)) {
      if ("text" in w) this.#sendText(w.text, w.size, w.seq, w.action);
      else this.#lane?.send(w.to, w.channel, w.bytes);
    }
  }
  /** A JSON-RPC message: now, or once the link is back. False when there is no room for it. */
  #sendText(text, size, seq, action) {
    const socket = this.#socket;
    if (socket && this.status === "connected") {
      this.#lane?.flush();
      socket.send(text);
      if (seq !== void 0) this.#outbox.sent(seq, text, size, action ?? "null");
      return true;
    }
    return this.#outbox.hold(seq === void 0 ? { text, size } : { text, size, seq, action: action ?? "null" });
  }
  #fits(message) {
    const size = utf8Length(message);
    if (size > this.limits.jsonBytes) {
      throw new RangeError("Spaces: " + size + " bytes is over the space limit of " + this.limits.jsonBytes + ".");
    }
    return size;
  }
  #live() {
    if (this.#ended) throw new SpaceError("ended", "Spaces: this space has ended.");
    const socket = this.#socket;
    if (!socket || this.status !== "connected") throw new SpaceError("connection", "Spaces: not connected just now.");
    return socket;
  }
  /* ---- what Skalet sends ---- */
  #notification(method, p) {
    switch (method) {
      case "space.state": {
        const ack = whole(p.ack);
        if (ack !== null) this.#settle(ack);
        if ("state" in p) this.#full(p);
        else if ("delta" in p && this.features.includes(FEATURE.delta)) {
          this.#tick = whole(p.tick) ?? this.#tick;
          const delta = p.delta ?? null;
          this.#events.emit("state", this.state, { tick: this.#tick, ack: this.#ack, delta });
        }
        break;
      }
      case "space.members": {
        const members2 = readMembers(p.members);
        if (members2) this.#setMembers(members2);
        break;
      }
      case "space.leader": {
        let leader;
        if (isMemberNumber(p.leader)) leader = p.leader;
        else if (p.leader === 0 || p.leader === null) leader = null;
        if (this.features.includes(FEATURE.leader) && leader !== void 0 && leader !== this.leader) {
          this.leader = leader;
          this.#events.emit("leader", leader);
        }
        break;
      }
      case "space.message": {
        const from = isMemberNumber(p.from) || p.from === "rules" ? p.from : null;
        const channel = whole(p.channel);
        if (from === null || channel === null || channel > 255) break;
        this.#events.emit("message", from, channel, p.data ?? null);
        break;
      }
      case "space.rejected": {
        const seq = whole(p.seq);
        if (seq === null || typeof p.code !== "string" || !REJECT_CODES.includes(p.code)) break;
        const action = this.#outbox.take(seq), message = typeof p.message === "string" ? p.message : "";
        this.#events.emit("rejected", {
          seq,
          code: p.code,
          message,
          ...action !== void 0 ? { action: JSON.parse(action) } : {}
        });
        break;
      }
      case "space.closed":
        this.#note = {
          reason: CLOSED_REASONS.includes(String(p.reason)) ? p.reason : "closed",
          message: typeof p.message === "string" ? p.message : "The space closed."
        };
        break;
      default:
        break;
    }
  }
  /** A full state: its members, then the state. */
  #full(p) {
    this.#tick = whole(p.tick) ?? this.#tick;
    const members2 = readMembers(p.members);
    if (members2) this.#setMembers(members2);
    this.state = p.state ?? null;
    this.#first?.resolve();
    this.#first = null;
    this.#events.emit("state", this.state, { tick: this.#tick, ack: this.#ack });
  }
  #setMembers(members2) {
    if (JSON.stringify(members2) === JSON.stringify(this.members)) return;
    this.members = members2;
    this.#events.emit("members", members2);
  }
  /** Skalet has every act up to ack. */
  #settle(ack) {
    if (ack <= this.#ack) return;
    this.#ack = ack;
    this.#outbox.settle(ack);
  }
  /* ---- losing the link, and the end ---- */
  #lost(code, reason) {
    this.#socket = null;
    if (this.#ended) return;
    const note = this.#note;
    if (note) return this.#end(note.reason, note.message, code);
    if (code === CLOSE.left) return this.#end("left", reason || "Skalet ended this member.", code);
    if (code === CLOSE.replaced) return this.#end("replaced", "This member connected again elsewhere.", code);
    if (code === CLOSE.closed) return this.#end("closed", reason || "The space closed.", code);
    if (code === CLOSE.expired) return this.#end("credential-expired", "This member\u2019s credential expired.", code);
    this.#lane?.flush();
    this.#outbox.lost();
    this.#lastCode = code;
    this.#setStatus("reconnecting");
    this.#scheduleRetry();
  }
  #scheduleRetry() {
    this.#attempt++;
    if (this.#attempt > RECONNECT.attempts) {
      this.#end("lost", "Spaces: Skalet could not be reached again.", this.#lastCode);
      return;
    }
    const delay = Math.min(RECONNECT.stepMs * this.#attempt, RECONNECT.maxMs);
    this.#retry = setTimeout(() => {
      this.#retry = null;
      this.#reconnect();
    }, delay);
  }
  #reconnect() {
    const token = this.#token;
    if (this.#ended || !token) return;
    this.#open({ resume: token }).catch((error) => {
      if (this.#ended) return;
      if (error instanceof SpaceError && error.rpc !== void 0) {
        let reason = "refused";
        if (error.code === "expired") reason = "credential-expired";
        else if (error.code === "closed") reason = "closed";
        this.#end(reason, error.message, 0);
      } else this.#scheduleRetry();
    });
  }
  /** The page may have its network back: try again now rather than at the next attempt's time. */
  #wake() {
    if (this.#retry === null || this.#ended) return;
    clearTimeout(this.#retry);
    this.#retry = null;
    this.#reconnect();
  }
  #setStatus(status) {
    if (this.status === status) return;
    this.status = status;
    this.#events.emit("status", status);
  }
  #end(reason, message, code) {
    if (this.#ended) return;
    this.#ended = true;
    if (this.#retry !== null) clearTimeout(this.#retry);
    this.#retry = null;
    this.#unwake?.();
    this.#unwake = null;
    const socket = this.#socket;
    this.#socket = null;
    socket?.close(1e3, "ended");
    this.#lane?.end();
    this.#outbox.clear();
    if (reason !== "lost" && reason !== "replaced") clearToken(this.id);
    this.#first?.reject(new SpaceError("ended", message));
    this.#first = null;
    this.#setStatus("disconnected");
    this.#events.emit("closed", { reason, message, code });
    this.#events.clear();
  }
};

// web/spaces/index.ts
async function join(options = {}) {
  if (options.via !== void 0) {
    if (options.via !== "parent") throw new RangeError("Spaces: join()'s via is 'parent'.");
    return joinViaParent();
  }
  const link = parseLink(options.link ?? env2.location()?.href ?? "");
  if (!link.space) return new LocalSpace(options);
  return RemoteSpace.join(link, options);
}
var spaces = Object.freeze({ join, open, info, bridge });

// web/net/codec.ts
var EMPTY = new Uint8Array(0);
var SCRATCH = new ArrayBuffer(8);
var F32 = new Float32Array(SCRATCH);
var F64 = new Float64Array(SCRATCH);
var FB = new Uint8Array(SCRATCH);
var LE = new Uint8Array(new Uint16Array([1]).buffer)[0] === 1;
function utf8len(s) {
  let n = 0;
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i);
    if (c < 128) n += 1;
    else if (c < 2048) n += 2;
    else if (c >= 55296 && c <= 56319 && i + 1 < s.length && (s.charCodeAt(i + 1) & 64512) === 56320) {
      n += 4;
      i++;
    } else n += 3;
  }
  return n;
}
function utf8write(s, b, p) {
  for (let i = 0; i < s.length; i++) {
    let c = s.charCodeAt(i);
    if (c < 128) b[p++] = c;
    else if (c < 2048) {
      b[p++] = 192 | c >> 6;
      b[p++] = 128 | c & 63;
    } else if (c >= 55296 && c <= 56319 && i + 1 < s.length && (s.charCodeAt(i + 1) & 64512) === 56320) {
      c = 65536 + (c - 55296 << 10) + (s.charCodeAt(++i) - 56320);
      b[p++] = 240 | c >> 18;
      b[p++] = 128 | c >> 12 & 63;
      b[p++] = 128 | c >> 6 & 63;
      b[p++] = 128 | c & 63;
    } else {
      if (c >= 55296 && c <= 57343) c = 65533;
      b[p++] = 224 | c >> 12;
      b[p++] = 128 | c >> 6 & 63;
      b[p++] = 128 | c & 63;
    }
  }
  return p;
}
var decoder = null;
function utf8read(b, start, end) {
  if (end <= start) return "";
  if (end - start <= 32) {
    let s = "";
    let i = start;
    for (; i < end; i++) {
      const c = b[i];
      if (c >= 128) break;
      s += String.fromCharCode(c);
    }
    if (i === end) return s;
  }
  decoder ??= new env.TextDecoder();
  return decoder.decode(b.subarray(start, end));
}
var Writer = class {
  buf;
  pos = 0;
  constructor(size = 256) {
    this.buf = new Uint8Array(size);
  }
  reset() {
    this.pos = 0;
    return this;
  }
  /** Makes room for n more bytes. */
  ensure(n) {
    const need = this.pos + n;
    if (need > this.buf.length) {
      let len = this.buf.length * 2 || 256;
      while (len < need) len *= 2;
      const next = new Uint8Array(len);
      next.set(this.buf.subarray(0, this.pos));
      this.buf = next;
    }
    return this;
  }
  u8(v) {
    this.ensure(1);
    this.buf[this.pos++] = v;
    return this;
  }
  i8(v) {
    return this.u8(v);
  }
  bool(v) {
    return this.u8(v ? 1 : 0);
  }
  u16(v) {
    this.ensure(2);
    const b = this.buf, p = this.pos;
    b[p] = v;
    b[p + 1] = v >>> 8;
    this.pos = p + 2;
    return this;
  }
  i16(v) {
    return this.u16(v);
  }
  u32(v) {
    this.ensure(4);
    const b = this.buf, p = this.pos;
    b[p] = v;
    b[p + 1] = v >>> 8;
    b[p + 2] = v >>> 16;
    b[p + 3] = v >>> 24;
    this.pos = p + 4;
    return this;
  }
  i32(v) {
    return this.u32(v);
  }
  f32(v) {
    this.ensure(4);
    const b = this.buf, p = this.pos;
    F32[0] = v;
    if (LE) for (let i = 0; i < 4; i++) b[p + i] = FB[i];
    else for (let i = 0; i < 4; i++) b[p + i] = FB[3 - i];
    this.pos = p + 4;
    return this;
  }
  f64(v) {
    this.ensure(8);
    const b = this.buf, p = this.pos;
    F64[0] = v;
    if (LE) for (let i = 0; i < 8; i++) b[p + i] = FB[i];
    else for (let i = 0; i < 8; i++) b[p + i] = FB[7 - i];
    this.pos = p + 8;
    return this;
  }
  /** Unsigned LEB128 for whole numbers 0 to 2^53 - 1: one byte below 128. */
  varint(v) {
    if (!Number.isSafeInteger(v) || v < 0)
      throw new RangeError("@skalet/net: varint takes a whole number from 0 to 2^53 - 1, got " + v);
    this.ensure(8);
    const b = this.buf;
    let p = this.pos;
    while (v >= 128) {
      b[p++] = v & 127 | 128;
      v = Math.floor(v / 128);
    }
    b[p++] = v;
    this.pos = p;
    return this;
  }
  /** Signed varint (zigzag): small negative numbers stay small. */
  svarint(v) {
    return this.varint(v >= 0 ? v * 2 : -v * 2 - 1);
  }
  /** A string: its UTF-8 byte length as a varint, then the bytes. */
  str(s) {
    const n = utf8len(s);
    this.varint(n).ensure(n);
    this.pos = utf8write(s, this.buf, this.pos);
    return this;
  }
  /** Bytes as they are, no length. */
  raw(bytes) {
    this.ensure(bytes.length);
    this.buf.set(bytes, this.pos);
    this.pos += bytes.length;
    return this;
  }
  /** Bytes with their length as a varint. */
  bytes(bytes) {
    return this.varint(bytes.length).raw(bytes);
  }
  /** v in [min, max] as 16 bits: a position to about 1/65535 of the range. */
  q16(v, min, max) {
    return this.u16(Math.round(unit(v, min, max) * 65535));
  }
  /** v in [min, max] as 8 bits. */
  q8(v, min, max) {
    return this.u8(Math.round(unit(v, min, max) * 255));
  }
  /** What has been written so far, as a view (no copy). */
  view() {
    return this.buf.subarray(0, this.pos);
  }
};
function unit(v, min, max) {
  const t = (v - min) / (max - min);
  if (!(t > 0)) return 0;
  return Math.min(t, 1);
}
var Reader = class {
  buf = EMPTY;
  pos = 0;
  end = 0;
  constructor(buf, pos = 0, end) {
    if (buf) this.set(buf, pos, end);
  }
  set(buf, pos = 0, end = buf.length) {
    this.buf = buf;
    this.pos = pos;
    this.end = Math.min(end, buf.length);
    return this;
  }
  /** Bytes not yet read. */
  left() {
    return this.end > this.pos ? this.end - this.pos : 0;
  }
  /** True once a read went past the end: everything read from then on was zeros. */
  get overrun() {
    return this.pos > this.end;
  }
  skip(n) {
    this.pos += n;
    return this;
  }
  u8() {
    const p = this.pos++;
    return p < this.end ? this.buf[p] : 0;
  }
  i8() {
    return this.u8() << 24 >> 24;
  }
  bool() {
    return this.u8() !== 0;
  }
  u16() {
    const b = this.buf, p = this.pos;
    this.pos = p + 2;
    return p + 2 <= this.end ? b[p] | b[p + 1] << 8 : 0;
  }
  i16() {
    return this.u16() << 16 >> 16;
  }
  i32() {
    const b = this.buf, p = this.pos;
    this.pos = p + 4;
    return p + 4 <= this.end ? b[p] | b[p + 1] << 8 | b[p + 2] << 16 | b[p + 3] << 24 : 0;
  }
  u32() {
    return this.i32() >>> 0;
  }
  f32() {
    const b = this.buf, p = this.pos;
    this.pos = p + 4;
    if (p + 4 > this.end) return 0;
    if (LE) for (let i = 0; i < 4; i++) FB[i] = b[p + i];
    else for (let i = 0; i < 4; i++) FB[3 - i] = b[p + i];
    return F32[0];
  }
  f64() {
    const b = this.buf, p = this.pos;
    this.pos = p + 8;
    if (p + 8 > this.end) return 0;
    if (LE) for (let i = 0; i < 8; i++) FB[i] = b[p + i];
    else for (let i = 0; i < 8; i++) FB[7 - i] = b[p + i];
    return F64[0];
  }
  varint() {
    let v = 0;
    let mul = 1;
    for (let i = 0; i < 8; i++) {
      const c = this.u8();
      v += (c & 127) * mul;
      if (c < 128) return v;
      mul *= 128;
    }
    return v;
  }
  svarint() {
    const v = this.varint();
    return v % 2 ? -(v + 1) / 2 : v / 2;
  }
  str() {
    const n = this.varint();
    const p = this.pos;
    this.pos = p + n;
    return utf8read(this.buf, p, Math.min(p + n, this.end));
  }
  /** n bytes as a view (no copy). Copy them if you keep them after the message handler returns. */
  raw(n) {
    const p = this.pos;
    this.pos = p + n;
    return this.buf.subarray(Math.min(p, this.end), Math.min(p + n, this.end));
  }
  bytes() {
    return this.raw(this.varint());
  }
  q16(min, max) {
    return min + this.u16() / 65535 * (max - min);
  }
  q8(min, max) {
    return min + this.u8() / 255 * (max - min);
  }
  /** The bytes not yet read, as a view. */
  rest() {
    return this.raw(this.left());
  }
  /** The bytes not yet read, as UTF-8 text. */
  text() {
    const p = this.pos;
    this.pos = Math.max(p, this.end);
    return utf8read(this.buf, p, this.end);
  }
};
function toBytes2(data) {
  if (data === null || data === void 0) return EMPTY;
  if (data instanceof Uint8Array) return data;
  if (isWriter(data)) return data.buf.subarray(0, data.pos);
  if (ArrayBuffer.isView(data)) return new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
  if (data instanceof ArrayBuffer || Object.prototype.toString.call(data) === "[object ArrayBuffer]")
    return new Uint8Array(data);
  throw new TypeError("@skalet/net: data must be a Writer, Uint8Array, ArrayBuffer, typed array or string");
}
function isWriter(data) {
  if (data instanceof Writer) return true;
  const w = data;
  return w.buf instanceof Uint8Array && typeof w.pos === "number" && typeof w.view === "function";
}

// web/net/emitter.ts
var NONE = Object.freeze([]);
var Emitter2 = class {
  handlers = {};
  on(name, fn) {
    this.handlers[name] = [...this.handlers[name] ?? NONE, fn];
    return this;
  }
  off(name, fn) {
    const list = this.handlers[name];
    if (list) this.handlers[name] = list.filter((f) => f !== fn);
    return this;
  }
  listeners(name) {
    return this.handlers[name] ?? NONE;
  }
  emit(name, ...args) {
    for (const fn of this.listeners(name)) {
      try {
        fn(...args);
      } catch (error) {
        report(error);
      }
    }
  }
};

// web/net/sender.ts
function dest(to) {
  if (to === ALL) return "all";
  if (to === LEADER) return "leader";
  return to === RULES ? "rules" : to;
}
var Sender = class extends Emitter2 {
  id = 0;
  leaderId = 0;
  connected = false;
  maxMsg = LIMITS.message;
  /** The SDK's binary lane, once in the space. */
  bin = null;
  /** stream() messages this side dropped, offline. */
  dropped = 0;
  #loopback;
  #autoFlush;
  #held = [];
  #heldBytes = 0;
  #lb = [];
  #user = new Writer(512);
  #text = new Writer(256);
  #reader = new Reader();
  #inLoopback = false;
  #queued = false;
  #flushNow = () => this.flush();
  constructor(loopback, autoFlush) {
    super();
    this.#loopback = loopback;
    this.#autoFlush = autoFlush;
  }
  begin() {
    return shrink(this.#user).reset();
  }
  send(to, channel, data) {
    this.#app(to, channel, data, false);
  }
  stream(to, channel, data) {
    this.#app(to, channel, data, true);
  }
  flush() {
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
  #app(to, channel, data, unreliable) {
    if (!Number.isInteger(channel) || channel < 0 || channel > MAX_CHANNEL) {
      throw new RangeError("@skalet/net: a channel is 0 to " + MAX_CHANNEL);
    }
    if (!Number.isInteger(to) || to < 0 || to > 255) {
      throw new RangeError("@skalet/net: to must be ALL, LEADER, RULES or a member");
    }
    let b;
    if (typeof data === "string") {
      const w = this.#text.reset();
      w.ensure(utf8len(data));
      w.pos = utf8write(data, w.buf, 0);
      b = w.view();
    } else b = toBytes2(data);
    const self = this.id !== 0 && (to === this.id || to === LEADER && this.id === this.leaderId);
    if (b.length > this.maxMsg && !self) {
      throw new RangeError(`@skalet/net: a message of ${b.length} bytes is over the space's limit of ${this.maxMsg}`);
    }
    if (unreliable && b.length > LIMITS.unreliablePayload) unreliable = false;
    if (this.#loopback && (self || to === ALL)) this.#lb.push({ to, channel, bytes: b.slice(), unreliable });
    if (!self) {
      const bin = this.bin;
      if (unreliable && !this.connected) this.dropped++;
      else if (bin && this.#autoFlush && !this.#held.length) {
        if (unreliable) bin.stream(dest(to), channel, b);
        else bin.send(dest(to), channel, b);
      } else {
        if (this.#heldBytes > LIMITS.message) {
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
  #runLoopback() {
    if (this.#inLoopback) return;
    this.#inLoopback = true;
    const queue = this.#lb;
    this.#lb = [];
    try {
      for (const m of queue) this.dispatch(this.id, m.channel, m.bytes, 0, m.bytes.length, !m.unreliable);
    } finally {
      this.#inLoopback = false;
    }
  }
  // The hot path: one Reader, rewound for each listener, nothing allocated.
  dispatch(from, channel, b, s, e, reliable) {
    const r = this.#reader;
    for (const fn of this.listeners("message")) {
      r.set(b, s, e);
      try {
        fn(from, channel, r, reliable);
      } catch (error) {
        report(error);
      }
    }
  }
};
function shrink(w) {
  if (w.pos === 0 && w.buf.length > 65536) w.buf = new Uint8Array(2048);
  return w;
}

// web/net/client.ts
function connect(options = {}) {
  return new Net(options);
}
var messageOf = (error) => error instanceof Error ? error.message : "the space could not be joined";
var JOIN = ["link", "name", "role", "features", "expect", "via", "WebSocket"];
function joinOptions(o) {
  const join2 = { binary: true };
  for (const key2 of JOIN) if (o[key2] !== void 0) join2[key2] = o[key2];
  return join2;
}
var Net = class extends Sender {
  name = "";
  role = "participant";
  peers = /* @__PURE__ */ new Map();
  lane = "none";
  closed = false;
  rtt = 0;
  jitter = 0;
  space = null;
  /** The other members, by number. */
  #members = /* @__PURE__ */ new Map();
  /** Whether this connection joined its space itself, and so leaves it when it can't use it. */
  #ours;
  #off = [];
  /** The space's clock minus this one: the wall clock until the first sample. */
  #offset = Date.now() - clock();
  #offsetSet = false;
  #samples = [];
  #ping = null;
  constructor(o) {
    super(o.loopback ?? false, o.autoFlush ?? true);
    const space = o.space;
    this.#ours = !space;
    const joining = space ? Promise.resolve(space) : spaces.join(joinOptions(o));
    joining.then(
      (s) => this.#attach(s),
      (error) => this.#final(error instanceof SpaceError ? error.code : "error", messageOf(error))
    );
  }
  get stats() {
    const s = this.bin?.stats;
    return {
      framesIn: s?.framesIn ?? 0,
      framesOut: s?.framesOut ?? 0,
      bytesIn: s?.bytesIn ?? 0,
      bytesOut: s?.bytesOut ?? 0,
      dropped: (s?.dropped ?? 0) + this.dropped
    };
  }
  isLeader() {
    return this.id !== 0 && this.id === this.leaderId;
  }
  now() {
    return clock() + this.#offset;
  }
  member(id) {
    const space = this.space;
    if (space && id === this.id) return { ...space.member, connected: this.connected, away: !this.connected };
    return this.#members.get(id);
  }
  close() {
    if (this.closed) return;
    this.flush();
    const space = this.space;
    this.#final("left", "This member left.");
    void space?.leave();
  }
  #attach(space) {
    if (this.closed) {
      if (this.#ours) void space.leave();
      return;
    }
    if (space.status === "disconnected") {
      this.#final("closed", "This space has ended.");
      return;
    }
    const bin = space.binary;
    if (!bin || !space.features.includes("leader.v1")) {
      if (this.#ours) void space.leave();
      this.#final("unavailable", "This space has no binary lane, or no leader.");
      return;
    }
    this.space = space;
    this.id = space.member.n;
    this.name = space.member.name;
    this.role = space.member.role;
    this.leaderId = space.leader ?? 0;
    this.maxMsg = space.limits.binaryBytes;
    this.connected = space.status === "connected";
    for (const m of space.members) {
      if (m.n === this.id) continue;
      this.#members.set(m.n, m);
      this.peers.set(m.n, m.name);
    }
    this.#off = [
      space.on("members", (list) => this.#onMembers(list)),
      space.on("leader", (n) => {
        this.leaderId = n ?? 0;
        this.emit("leader", this.leaderId);
      }),
      space.on("status", (status) => {
        if (status === "reconnecting") this.#down();
        else if (status === "connected") this.#up();
      }),
      space.on("closed", (c) => this.#final(c.reason, c.message)),
      bin.on("message", (from, channel, bytes, reliable) => {
        let peer;
        if (from === "rules") peer = RULES;
        else if (from === "skalet") peer = 0;
        else peer = from;
        this.dispatch(peer, channel, bytes, 0, bytes.length, reliable);
      })
    ];
    this.bin = bin;
    if (this.connected) {
      this.#setLane("ws");
      this.#startPing();
    }
    this.emit("open", { id: this.id, leaderId: this.leaderId, peers: this.peers });
    this.flush();
  }
  /** The SDK's members list: who joined, who left, who went away and who came back since the last one. */
  #onMembers(list) {
    const next = /* @__PURE__ */ new Map();
    for (const m of list) if (m.n !== this.id) next.set(m.n, m);
    for (const [n, m] of this.#members) {
      if (next.get(n)?.id === m.id) continue;
      this.#members.delete(n);
      this.peers.delete(n);
      this.emit("leave", n);
    }
    for (const [n, m] of next) {
      const was = this.#members.get(n);
      this.#members.set(n, m);
      if (!was) {
        this.peers.set(n, m.name);
        this.emit("peer", n, m.name);
      } else if (was.away !== m.away) this.emit(m.away ? "away" : "back", n);
    }
  }
  #down() {
    if (!this.connected) return;
    this.connected = false;
    env.clearTimeout(this.#ping);
    this.#setLane("none");
    this.emit("disconnect");
  }
  #up() {
    if (this.connected || this.closed) return;
    this.connected = true;
    this.#setLane("ws");
    this.#startPing();
    this.emit("resume");
    this.flush();
  }
  /* ---- the clock: quick samples first, then one a second ---- */
  #startPing() {
    env.clearTimeout(this.#ping);
    let n = 0;
    const tick = () => {
      const space = this.space;
      if (!this.connected || this.closed || !space) return;
      space.time().then(
        (t) => this.#sample(t.time, t.rtt),
        () => {
        }
      );
      this.#ping = env.setTimeout(tick, ++n < 6 ? 100 : 1e3);
    };
    tick();
  }
  // NTP-style: of the last 8 samples, trust the one with the lowest round trip (least queueing), and slew small
  // corrections so time never jumps.
  #sample(time, rtt) {
    if (!(rtt >= 0 && rtt <= 1e4) || this.closed) return;
    this.rtt = this.rtt ? this.rtt + (rtt - this.rtt) * 0.125 : rtt;
    this.jitter += (Math.abs(rtt - this.rtt) - this.jitter) * 0.125;
    const s = this.#samples;
    s.push(rtt, time - clock());
    if (s.length > 16) s.splice(0, 2);
    let best = 0;
    for (let i = 2; i < s.length; i += 2) if (s[i] < s[best]) best = i;
    const target = s[best + 1];
    if (!this.#offsetSet || Math.abs(target - this.#offset) > 25) {
      this.#offset = target;
      this.#offsetSet = true;
    } else this.#offset += (target - this.#offset) * 0.1;
  }
  #setLane(lane) {
    if (this.lane === lane) return;
    this.lane = lane;
    this.emit("lane", lane);
  }
  #final(reason, message) {
    if (this.closed) return;
    this.closed = true;
    this.connected = false;
    env.clearTimeout(this.#ping);
    this.#setLane("none");
    for (const off of this.#off) off();
    this.#off = [];
    this.bin = null;
    this.emit("close", reason, message);
  }
};

// web/net/hooks.ts
var T = {
  STATE: 0,
  INPUT: 1,
  ACT: 2,
  LOG: 3,
  REJECT: 4,
  WANT: 5,
  CHUNK: 6,
  MEMBER: 7,
  CHECK: 8,
  DRIFT: 9
};
var CHANNELS = 16;

// web/net/interp.ts
var Interp = class {
  size;
  times;
  values;
  head = 0;
  count = 0;
  out = null;
  constructor(size = 32) {
    this.size = size;
    this.times = new Float64Array(size);
    this.values = Array.from({ length: size });
  }
  /** Adds a state stamped with hub time t. States not newer than the newest are ignored. */
  push(t, v) {
    const n = this.size;
    if (this.count && t <= this.times[(this.head - 1 + n) % n]) return false;
    this.times[this.head] = t;
    this.values[this.head] = v;
    this.head = (this.head + 1) % n;
    if (this.count < n) this.count++;
    this.out ??= { a: v, b: v, t: 0, over: 0 };
    return true;
  }
  /** Where to draw at hub time t, or null before the first state. */
  sample(t) {
    const o = this.out;
    if (!this.count || !o) return null;
    const n = this.size, newest = (this.head - 1 + n) % n;
    for (let k = 0; k < this.count; k++) {
      const i = (newest - k + n) % n;
      const ti = this.times[i];
      if (ti <= t) {
        if (k === 0) {
          o.a = o.b = this.values[i];
          o.t = 1;
          o.over = t - ti;
          return o;
        }
        const j = (i + 1) % n, tj = this.times[j];
        o.a = this.values[i];
        o.b = this.values[j];
        o.t = (t - ti) / (tj - ti);
        o.over = 0;
        return o;
      }
    }
    const oldest = (newest - this.count + 1 + n) % n;
    o.a = o.b = this.values[oldest];
    o.t = 0;
    o.over = 0;
    return o;
  }
  newest() {
    return this.count ? this.values[(this.head - 1 + this.size) % this.size] : null;
  }
  clear() {
    this.count = 0;
    this.head = 0;
  }
};
function lerp(a, b, t) {
  return a + (b - a) * t;
}

// web/net/members.ts
function members(net) {
  const out = [];
  for (const id of net.peers.keys()) if (id !== RULES) out.push(id);
  if (net.id !== 0) out.push(net.id);
  return out.sort((a, b) => a - b);
}

// web/net/netsim.ts
var Lane2 = class {
  bytes = 0;
  #q = [];
  #free = 0;
  #last = 0;
  #armed = false;
  #o;
  constructor(o) {
    this.#o = o;
  }
  push(n, run) {
    const o = this.#o, now = clock();
    this.#free = Math.max(this.#free, now) + (o.kbps ? n * 8 / o.kbps : 0);
    this.#last = Math.max(this.#last, this.#free + (o.lag ?? 0) / 2 + Math.random() * (o.jitter ?? 0));
    this.bytes += n;
    this.#q.push([this.#last, n, run]);
    this.#arm();
  }
  /** Everything queued, now and in order. */
  flush() {
    for (const [, n, run] of this.#q.splice(0)) {
      this.bytes -= n;
      run();
    }
  }
  #arm() {
    const head = this.#q[0];
    if (this.#armed || !head) return;
    this.#armed = true;
    env.setTimeout(
      () => {
        this.#armed = false;
        while (this.#q.length && this.#q[0][0] <= clock() + 1) {
          const [, n, run] = this.#q.shift();
          this.bytes -= n;
          run();
        }
        this.#arm();
      },
      Math.max(0, head[0] - clock())
    );
  }
};
function lossy(f, percent, S) {
  if (!percent || f[0] !== 0) return f;
  const c = new Cursor().reset(f, 1, f.length), keep = new Writer(f.length).u8(0);
  let at = 1, lost = 0;
  while (c.next()) {
    if (c.unreliable && Math.random() * 100 < percent) lost++;
    else keep.raw(f.subarray(at, c.pos));
    at = c.pos;
  }
  if (!lost) return f;
  S.lost += lost;
  return keep.pos > 1 ? keep.view().slice() : null;
}
function asBytes(data) {
  if (data instanceof Uint8Array) return data;
  return data instanceof ArrayBuffer ? new Uint8Array(data) : null;
}
function netsim(o, WebSocket) {
  const found = WebSocket ?? globalThis.WebSocket;
  if (!found) throw new Error("@skalet/net: this environment has no WebSocket");
  const WS = found, loss = o.loss ?? 0;
  const S = class {
    static lost = 0;
    binaryType = "arraybuffer";
    onopen = null;
    onmessage = null;
    onclose = null;
    onerror = null;
    #ws;
    #up = new Lane2(o);
    #down = new Lane2(o);
    constructor(url, protocols) {
      const ws = this.#ws = new WS(url, protocols);
      ws.binaryType = "arraybuffer";
      ws.onopen = (e) => this.#down.push(0, () => this.onopen?.(e));
      ws.onmessage = (e) => {
        const data = e.data;
        if (typeof data === "string") {
          this.#down.push(data.length, () => this.onmessage?.({ data }));
          return;
        }
        const bytes = asBytes(data), f = bytes && lossy(bytes, loss, S);
        if (f) this.#down.push(f.length, () => this.onmessage?.({ data: f.slice().buffer }));
      };
      ws.onclose = (e) => this.#down.push(0, () => this.onclose?.(e));
      ws.onerror = (e) => this.#down.push(0, () => this.onerror?.(e));
    }
    get readyState() {
      return this.#ws.readyState;
    }
    get protocol() {
      return this.#ws.protocol;
    }
    get bufferedAmount() {
      return this.#ws.bufferedAmount + this.#up.bytes;
    }
    send(data) {
      if (typeof data === "string") {
        this.#up.push(data.length, () => this.#ws.send(data));
        return;
      }
      const f = lossy(data instanceof Uint8Array ? data.slice() : new Uint8Array(data.slice(0)), loss, S);
      if (f) this.#up.push(f.length, () => this.#ws.send(f));
    }
    // At once, after what is still queued: a page that unloads runs no more timers, and a close left waiting for one
    // would reach Skalet as a dropped link, an away member, instead of a clean leave.
    close(code, reason) {
      this.#up.flush();
      this.#ws.close(code, reason);
    }
  };
  return S;
}
var KEYS = ["lag", "jitter", "loss", "kbps"];
function netParams(search = env.location?.search ?? "") {
  const m = /[?&]net=([^&#]*)/.exec(search);
  if (!m) return null;
  let text = "";
  try {
    text = decodeURIComponent(m[1] ?? "");
  } catch {
    return null;
  }
  const o = {};
  for (const part of text.split(",")) {
    const [k = "", v = ""] = part.split(":");
    const n = Number(v);
    if (k === "stats") o.stats = true;
    else if (KEYS.includes(k) && v !== "" && n >= 0 && n <= (k === "loss" ? 100 : 1e6)) o[k] = n;
  }
  return o;
}
function troubled(o) {
  return !!o && KEYS.some((k) => (o[k] ?? 0) > 0);
}

// web/net/overlay.ts
function overlay(net, line = () => "") {
  const doc = env.document;
  if (!doc?.createElement || !doc.body) return () => {
  };
  const el = doc.createElement("div");
  el.style.cssText = "position:fixed;left:4px;top:4px;z-index:2147483647;padding:2px 6px;font:11px/1.4 ui-monospace,monospace;color:#fff;background:rgba(0,0,0,.65);border-radius:3px;pointer-events:none;white-space:pre";
  doc.body.appendChild(el);
  let { bytesIn, bytesOut } = net.stats, t = clock(), timer = null, on = true;
  const kb = (n, s) => (n / 1024 / s).toFixed(1);
  const show = () => {
    if (!on) return;
    const s = net.stats, now = clock(), dt = Math.max(1e-3, (now - t) / 1e3);
    const first = line();
    el.textContent = (first ? first + "\n" : "") + "rtt " + Math.round(net.rtt) + " ms  jitter " + Math.round(net.jitter) + " ms\nin " + kb(s.bytesIn - bytesIn, dt) + " kB/s  out " + kb(s.bytesOut - bytesOut, dt) + " kB/s\ndropped " + s.dropped;
    ({ bytesIn, bytesOut } = s);
    t = now;
    timer = env.setTimeout(show, 500);
  };
  show();
  return () => {
    on = false;
    env.clearTimeout(timer);
    el.remove();
  };
}

// web/net/ticks.ts
var PHASE = 0.375;
var CATCH_UP = 8;
var Ticks = class {
  /** ms a tick. */
  ms;
  #acc;
  constructor(perSecond) {
    this.ms = 1e3 / perSecond;
    this.#acc = this.ms * PHASE;
  }
  /** Starts again from no time owed. */
  reset() {
    this.#acc = this.ms * PHASE;
  }
  /** A frame, dt ms after the one before. */
  add(dt) {
    this.#acc += dt;
    if (this.#acc > this.ms * CATCH_UP) this.#acc = this.ms * (CATCH_UP - 1 + PHASE);
  }
  /** Whether a tick is due. */
  get due() {
    return this.#acc >= this.ms;
  }
  take() {
    this.#acc -= this.ms;
  }
  /** How far this frame is from the last tick to the next, 0 to 1. */
  get alpha() {
    return Math.min(1, this.#acc / this.ms);
  }
};

// web/net/transfer.ts
var CHUNK = 6e4;
function sendChunks(net, type, to, id, bytes) {
  const size = Math.max(1024, Math.min(CHUNK, net.maxMsg - 64));
  const n = Math.max(1, Math.ceil(bytes.length / size));
  for (let i = 0; i < n; i++)
    net.send(
      to,
      type,
      net.begin().varint(id).varint(i).varint(n).raw(bytes.subarray(i * size, (i + 1) * size))
    );
}
var Assembler = class {
  #id = -1;
  #next = 0;
  #w = new Writer(1024);
  /** Adds a chunk; returns the whole once its last chunk is in. A newer transfer replaces one in progress. */
  add(r) {
    const id = r.varint(), i = r.varint(), n = r.varint();
    if (i === 0) {
      this.#id = id;
      this.#next = 0;
      this.#w.reset();
    }
    if (id !== this.#id || i !== this.#next || i >= n) return null;
    this.#w.raw(r.rest());
    this.#next++;
    if (this.#next < n) return null;
    this.#id = -1;
    const whole2 = this.#w.view().slice();
    this.#w.buf = new Uint8Array(1024);
    this.#w.reset();
    return whole2;
  }
};

// web/net/lockstep.ts
var isEnvelope = (e) => !!e && typeof e.t === "number" && Array.isArray(e.m) && Array.isArray(e.c) && Array.isArray(e.i) && e.w instanceof Uint8Array;
var Lockstep = class {
  #tick = 0;
  #delay = 0;
  #t;
  #check;
  /** The members who take part, each with the first tick it plays. */
  #members = /* @__PURE__ */ new Map([[1, 0]]);
  /** Inputs by tick, then by member. */
  #inputs = /* @__PURE__ */ new Map();
  /** Joins and leaves not yet in effect, in the order the leader decided them. */
  #changes = [];
  #loaded = true;
  #leading = true;
  #leaderId = 0;
  // Leading: the newcomers waiting for their state and the tick it goes at, and checksums.
  #wants = /* @__PURE__ */ new Map();
  #sums = /* @__PURE__ */ new Map();
  #theirs = /* @__PURE__ */ new Map();
  #transfers = 0;
  #asm = new Assembler();
  #w = new Writer(64);
  #rd = new Reader();
  #c;
  constructor(c) {
    this.#c = c;
    const tick = c.o.tick ?? 20;
    this.#t = new Ticks(tick);
    this.#check = c.o.check ?? Math.round(tick);
  }
  online(prev) {
    const { app, me, leader } = this.#c;
    this.#delay = Math.max(0, Math.round(this.#c.o.delay ?? 2));
    if (prev !== me) {
      app.leave?.(prev);
      if (this.#c.plays(me)) app.join?.(me);
    }
    this.#members = this.#mine();
    if (!leader) {
      this.#loaded = false;
      this.#inputs.clear();
    }
    this.#leaderId = -1;
    this.role();
  }
  /** The members this screen starts with: itself, from now, where it takes part. */
  #mine() {
    return this.#c.plays(this.#c.me) ? /* @__PURE__ */ new Map([[this.#c.me, this.#tick]]) : /* @__PURE__ */ new Map();
  }
  role() {
    const { net, leader, me } = this.#c, h = net ? net.leaderId : 0;
    if (h === this.#leaderId && leader === this.#leading) return;
    this.#leaderId = h;
    this.#leading = leader;
    this.#wants.clear();
    this.#sums.clear();
    this.#theirs.clear();
    if (leader) {
      if (!this.#loaded) {
        this.#loaded = true;
        this.#members = this.#mine();
        this.#changes = [];
      }
      const here = /* @__PURE__ */ new Set([me, ...this.#c.others()]);
      const members2 = /* @__PURE__ */ new Set([...this.#members.keys(), ...this.#changes.map((ch) => ch[1])]);
      for (const member of members2) if (!here.has(member)) this.#out(member);
    } else if (net && !this.#loaded) net.send(LEADER, T.WANT);
  }
  peer() {
  }
  leave(id) {
    if (!this.#leading) return;
    this.#wants.delete(id);
    if (this.#members.has(id) || this.#joining(id) >= 0) this.#out(id);
  }
  message(from, type, r) {
    const { net, codec } = this.#c;
    if (!net) return;
    if (type === T.INPUT) {
      const t = r.varint(), v = codec.input.read(r);
      if (!r.overrun && (this.#loaded ? t >= this.#tick && t < this.#tick + 1e3 : this.#inputs.size < 4096))
        this.#put(t, from, v);
    } else if (this.#leading) {
      if (type === T.WANT) this.#want(from);
      else if (type === T.CHECK) this.#compare(from, r.varint(), r.f64());
    } else if (from === net.leaderId) {
      if (type === T.MEMBER && this.#loaded) {
        const kind = r.u8(), member = r.u8(), t = r.varint();
        if (!r.overrun) this.#changes.push([t, member, kind]);
      } else if (type === T.CHUNK && !this.#loaded) this.#load(r);
      else if (type === T.DRIFT) this.#c.drift(this.#c.me, r.varint());
    }
  }
  frame(_now, dt) {
    if (!this.#loaded) return;
    const t = this.#t;
    t.add(dt);
    for (let n = 0; t.due && n < 8; n++) {
      this.#effect(this.#tick);
      if (!this.#ready(this.#tick)) break;
      t.take();
      this.#step();
    }
    this.#c.app.draw?.(t.alpha);
  }
  offline() {
    const { app, me } = this.#c;
    for (const member of this.#members.keys()) if (member !== me) app.leave?.(member);
    this.#members = this.#mine();
    this.#changes = [];
    this.#wants.clear();
    this.#loaded = true;
    this.#leading = true;
    this.#leaderId = 0;
    this.#delay = 0;
    for (const m of this.#inputs.values()) for (const member of m.keys()) if (member !== me) m.delete(member);
  }
  #put(t, member, v) {
    let m = this.#inputs.get(t);
    if (!m) this.#inputs.set(t, m = /* @__PURE__ */ new Map());
    m.set(member, v);
  }
  /** Puts the joins and leaves due by tick t into effect, in the leader's order. */
  #effect(t) {
    if (!this.#changes.some((ch) => ch[0] <= t)) return;
    const app = this.#c.app, due = this.#changes.filter((ch) => ch[0] <= t);
    this.#changes = this.#changes.filter((ch) => ch[0] > t);
    for (const [at, member, kind] of due) {
      if (kind === 1) {
        this.#members.set(member, at);
        app.join?.(member);
      } else {
        this.#members.delete(member);
        app.leave?.(member);
      }
    }
  }
  #ready(t) {
    const got = this.#inputs.get(t);
    for (const [member, since] of this.#members) if (t >= since + this.#delay && !got?.has(member)) return false;
    return true;
  }
  #step() {
    const { app, net, me, codec } = this.#c, t = this.#tick;
    if (this.#members.has(me)) {
      codec.input.write(this.#w.reset(), app.input ? app.input() : null);
      this.#put(t + this.#delay, me, codec.input.read(this.#rd.set(this.#w.view())));
      if (net)
        net.send(
          ALL,
          T.INPUT,
          net.begin().varint(t + this.#delay).raw(this.#w.view())
        );
    }
    const got = this.#inputs.get(t);
    for (const member of [...this.#members.keys()].sort((a, b) => a - b))
      app.control?.(member, got?.get(member) ?? null);
    app.step?.(this.#t.ms / 1e3);
    this.#inputs.delete(t);
    this.#tick = t + 1;
    if (net && this.#check > 0 && t % this.#check === 0 && app.checksum) {
      const sum = app.checksum();
      if (!this.#leading) net.send(LEADER, T.CHECK, net.begin().varint(t).f64(sum));
      else {
        this.#sums.set(t, sum);
        this.#sums.delete(t - this.#check * 16);
        for (const [member, theirs] of this.#theirs.get(t) ?? []) this.#compare(member, t, theirs);
        this.#theirs.delete(t);
      }
    }
    for (const [member, at] of this.#wants) {
      if (at > this.#tick) continue;
      this.#wants.delete(member);
      this.#give(member);
    }
  }
  /** On the leader: one member's checksum for tick t, against its own. */
  #compare(member, t, sum) {
    const mine = this.#sums.get(t);
    if (mine === void 0) {
      if (t >= this.#tick && t < this.#tick + 1e3)
        this.#theirs.set(t, [...this.#theirs.get(t) ?? [], [member, sum]]);
      return;
    }
    if (Object.is(mine, sum)) return;
    this.#c.drift(member, t);
    const net = this.#c.net;
    if (net) net.send(member, T.DRIFT, net.begin().varint(t));
  }
  /** The last join or leave of member still to come. */
  #next(member) {
    let last;
    for (const ch of this.#changes) if (ch[1] === member) last = ch;
    return last;
  }
  /** The tick a join of member waits for, or -1. */
  #joining(member) {
    const ch = this.#next(member);
    return ch?.[2] === 1 ? ch[0] : -1;
  }
  /** On the leader: member leaves after the last tick it has input for, which no member can have passed. */
  #out(member) {
    if (this.#next(member)?.[2] === 2) return;
    const since = this.#joining(member) >= 0 ? this.#joining(member) : this.#members.get(member) ?? -1;
    if (since < 0) return;
    let last = since + this.#delay - 1;
    for (const [t, m] of this.#inputs) if (t > last && m.has(member)) last = t;
    this.#change(2, member, Math.max(last + 1, this.#tick));
  }
  #change(kind, member, at) {
    this.#changes.push([at, member, kind]);
    const net = this.#c.net;
    if (net) net.send(ALL, T.MEMBER, net.begin().u8(kind).u8(member).varint(at));
  }
  /**
   * On the leader: a newcomer asks for the state. It is out first if it was in, then joins at a tick no member has
   * reached. An observer never joins: it gets the state at the next tick.
   */
  #want(member) {
    if (!this.#c.plays(member)) {
      this.#wants.set(member, this.#tick);
      return;
    }
    if (this.#members.has(member) || this.#joining(member) >= 0) this.#out(member);
    const at = Math.max(this.#tick + this.#delay + 1, this.#next(member)?.[0] ?? 0);
    this.#change(1, member, at);
    this.#wants.set(member, at);
  }
  /** On the leader, at the newcomer's first tick: the state, who takes part, what is to come, and the inputs from then on. */
  #give(member) {
    const { app, net, codec } = this.#c;
    if (!net) return;
    const body = new Writer(1024), i = [];
    codec.state.write(body, app.snapshot?.());
    for (const [t, m] of this.#inputs) {
      for (const [s, v] of m) {
        codec.input.write(this.#w.reset(), v);
        i.push([t, s, this.#w.view().slice()]);
      }
    }
    const w = new Writer(body.pos + 256);
    pack.write(w, { t: this.#tick, m: [...this.#members], c: this.#changes, i, w: body.view() });
    sendChunks(net, T.CHUNK, member, ++this.#transfers, w.view());
  }
  #load(r) {
    const whole2 = this.#asm.add(r);
    if (!whole2) return;
    const e = pack.read(new Reader(whole2));
    if (!isEnvelope(e)) return;
    const codec = this.#c.codec;
    this.#c.app.restore?.(codec.state.read(new Reader(e.w)));
    this.#tick = e.t;
    this.#members = new Map(e.m);
    this.#changes = e.c;
    for (const t of this.#inputs.keys()) if (t < e.t) this.#inputs.delete(t);
    for (const [t, s, b] of e.i) if (!this.#inputs.get(t)?.has(s)) this.#put(t, s, codec.input.read(new Reader(b)));
    this.#loaded = true;
    this.#t.reset();
  }
};

// web/net/log.ts
var isEnvelope2 = (e) => !!e && typeof e.s === "number" && Array.isArray(e.m) && Array.isArray(e.l) && e.w instanceof Uint8Array;
var Log = class {
  #seq = 0;
  #members = /* @__PURE__ */ new Set([1]);
  /** Each member's newest action in the log, by its own count. */
  #done = /* @__PURE__ */ new Map();
  #pending = [];
  #n = 0;
  #loaded = true;
  #early = [];
  #queue = [];
  #busy = false;
  #leading = true;
  #leaderId = 0;
  #transfers = 0;
  #asm = new Assembler();
  #w = new Writer(256);
  #rd = new Reader();
  #c;
  #sim;
  constructor(c, sim) {
    this.#c = c;
    this.#sim = sim;
    if (sim) c.app.simulate?.(true);
  }
  act(a) {
    const n = ++this.#n, net = this.#c.net;
    if (this.#leading || !net) {
      this.#take(this.#c.me, n, a);
      return;
    }
    this.#pending.push([n, a]);
    this.#ask(net, n, a);
  }
  online(prev) {
    const { me, leader } = this.#c, plays = this.#c.plays(me);
    if (prev !== me) {
      if (leader) {
        this.#entry(2, prev, 0, null);
        if (plays) this.#entry(1, me, 0, null);
      } else {
        this.#apply(2, prev, 0, null);
        if (plays) this.#apply(1, me, 0, null);
      }
    }
    if (!leader) {
      this.#loaded = false;
      this.#early = [];
    }
    this.#leaderId = -1;
    this.role();
  }
  role() {
    const { net, leader, me, app } = this.#c, h = net ? net.leaderId : 0;
    if (h === this.#leaderId && leader === this.#leading) return;
    this.#leaderId = h;
    this.#leading = leader;
    if (leader) {
      this.#loaded = true;
      this.#early = [];
      if (!this.#members.has(me) && this.#c.plays(me)) this.#entry(1, me, 0, null);
      const here = /* @__PURE__ */ new Set([me, ...this.#c.others()]);
      for (const id of this.#members) if (!here.has(id)) this.#entry(2, id, 0, null);
      const mine = this.#pending;
      this.#pending = [];
      for (const [n, a] of mine) this.#take(me, n, a);
    } else if (net) {
      if (!this.#loaded) net.send(LEADER, T.WANT);
      else for (const [n, a] of this.#pending) this.#ask(net, n, a);
    }
    if (this.#sim) app.simulate?.(leader);
  }
  peer() {
  }
  leave(id) {
    if (this.#leading && this.#members.has(id)) this.#entry(2, id, 0, null);
  }
  message(from, type, r) {
    const net = this.#c.net;
    if (this.#leading) {
      if (type === T.ACT) {
        const n = r.varint(), a = this.#c.codec.action.read(r);
        if (!r.overrun) this.#take(from, n, a);
      } else if (type === T.WANT) this.#give(from);
      return;
    }
    if (!net || from !== net.leaderId) return;
    if (type === T.LOG) {
      if (this.#loaded) this.#log(r);
      else this.#early.push(r.rest().slice());
    } else if (type === T.REJECT) this.#settle(r.varint());
    else if (type === T.CHUNK && !this.#loaded) this.#load(r);
  }
  frame() {
  }
  offline() {
    const { app, me } = this.#c;
    this.#leading = true;
    this.#leaderId = 0;
    this.#loaded = true;
    this.#early = [];
    for (const id of this.#members) {
      if (id === me) continue;
      this.#members.delete(id);
      app.leave?.(id);
    }
    if (this.#c.plays(me)) this.#members.add(me);
    const mine = this.#pending;
    this.#pending = [];
    for (const [n, a] of mine) this.#take(me, n, a);
    if (this.#sim) app.simulate?.(true);
  }
  #ask(net, n, a) {
    const w = net.begin().varint(n);
    this.#c.codec.action.write(w, a);
    net.send(LEADER, T.ACT, w);
  }
  /** On the leading member: checks an action and logs it. One at a time, so an action that apply() starts waits its turn. */
  #take(from, n, a) {
    this.#queue.push([from, n, a]);
    if (this.#busy) return;
    this.#busy = true;
    try {
      for (let next = this.#queue.shift(); next; next = this.#queue.shift()) {
        const [member, k, x] = next, { app, net } = this.#c;
        if (k <= (this.#done.get(member) ?? 0)) continue;
        if (this.#members.has(member) && (!app.validate || app.validate(member, x))) this.#entry(0, member, k, x);
        else if (net && member !== this.#c.me) net.send(member, T.REJECT, net.begin().varint(k));
      }
    } finally {
      this.#busy = false;
    }
  }
  /** On the leading member: the next entry, sent to everyone and applied here as they will read it. */
  #entry(kind, member, n, a) {
    const w = this.#w.reset().varint(++this.#seq).u8(kind).u8(member);
    let x = a;
    if (kind === 0) {
      const at = w.varint(n).pos;
      this.#c.codec.action.write(w, a);
      x = this.#c.codec.action.read(this.#rd.set(w.buf, at, w.pos));
    }
    this.#c.net?.send(ALL, T.LOG, w);
    this.#apply(kind, member, n, x);
  }
  #log(r) {
    const seq = r.varint(), kind = r.u8(), member = r.u8();
    const n = kind === 0 ? r.varint() : 0, a = kind === 0 ? this.#c.codec.action.read(r) : null;
    if (r.overrun || seq <= this.#seq) return;
    this.#seq = seq;
    this.#apply(kind, member, n, a);
  }
  #apply(kind, member, n, a) {
    const app = this.#c.app;
    if (kind === 0) {
      this.#done.set(member, n);
      if (member === this.#c.me) this.#settle(n);
      app.apply?.(member, a);
    } else if (kind === 1) {
      this.#members.add(member);
      app.join?.(member);
    } else {
      this.#members.delete(member);
      this.#done.delete(member);
      app.leave?.(member);
    }
  }
  #settle(n) {
    while (this.#pending.length && this.#pending[0][0] <= n) this.#pending.shift();
  }
  /** On the leading member: a newcomer asks for the state. One that takes part joins first, so the state has it. */
  #give(member) {
    const { app, net, codec } = this.#c;
    if (!net) return;
    if (!this.#members.has(member) && this.#c.plays(member)) this.#entry(1, member, 0, null);
    const state = app.snapshot?.(), raw = state instanceof Uint8Array, body = new Writer(1024);
    if (!raw) codec.state.write(body, state);
    const w = new Writer(body.pos + 256);
    pack.write(w, {
      s: this.#seq,
      m: [...this.#members],
      l: [...this.#done],
      w: raw ? state : body.view(),
      b: raw ? 1 : 0
    });
    sendChunks(net, T.CHUNK, member, ++this.#transfers, w.view());
  }
  #load(r) {
    const whole2 = this.#asm.add(r);
    if (!whole2) return;
    const e = pack.read(new Reader(whole2));
    if (!isEnvelope2(e)) return;
    this.#seq = e.s;
    this.#members = new Set(e.m);
    this.#done = new Map(e.l);
    this.#loaded = true;
    this.#c.app.restore?.(e.b ? e.w : this.#c.codec.state.read(new Reader(e.w)));
    const early = this.#early;
    this.#early = [];
    for (const bytes of early) this.#log(new Reader(bytes));
  }
};

// web/net/snapshot.ts
var RING = 64;
var WINDOW = 32;
var REPEAT = 6;
var KEEP_MS = 4e3;
var DEPTH = 2;
var BURST = 8;
var Follower = class {
  ack = -1;
  full = -Infinity;
  last = -1;
  applied = -1;
  sent = [];
  seqs = new Int32Array(RING).fill(-1);
  queue = [];
};
var values = (w) => new Map([...w].map(([k, e]) => [k, e.v]));
function same(a, w) {
  if (a.length !== w.pos) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== w.buf[i]) return false;
  return true;
}
var Snapshots = class {
  #stepping;
  #t;
  #every;
  #per;
  #keep;
  #since = 0;
  #ticks = 0;
  /** The leader this screen follows (its own number when it leads), and whether it leads. */
  #leaderId = 0;
  #leading = true;
  // Leading: the states sent, and each member's.
  #seq = 0;
  #last = /* @__PURE__ */ new Map();
  #followers = /* @__PURE__ */ new Map();
  // Following: the states in, and this screen's inputs.
  #ring = [];
  #rseq = new Int32Array(RING).fill(-1);
  #newest = -1;
  #world = null;
  #fresh = false;
  #past = new Interp(RING);
  #inSeq = 0;
  #pending = [];
  /** predict: this screen's own member after its last two ticks (a, b), on the newest state seq, up to input q. */
  #mine = null;
  /** Members who left the space, whose entities a state from before may still hold. */
  #left = /* @__PURE__ */ new Set();
  #w = new Writer(1024);
  #rd = new Reader();
  #c;
  #predicts;
  constructor(c, predicting) {
    this.#c = c;
    this.#predicts = predicting;
    this.#stepping = predicting || !!c.app.step;
    this.#t = new Ticks(c.o.tick ?? (predicting ? 60 : 30));
    this.#every = 1e3 / (c.o.rate ?? 20);
    this.#per = Math.max(1, Math.round(this.#every / this.#t.ms));
    this.#keep = Math.ceil(KEEP_MS / this.#t.ms);
    c.app.simulate?.(true);
  }
  /** predict, for a screen whose member takes part: an observer only watches. */
  get #predicting() {
    return this.#predicts && this.#c.plays(this.#c.me);
  }
  online(prev) {
    const { app, me } = this.#c;
    if (prev !== me) {
      app.leave?.(prev);
      if (this.#c.plays(me)) app.join?.(me);
    }
    this.#leaderId = -1;
    this.role();
  }
  role() {
    const { app, net, leader } = this.#c, h = net ? net.leaderId : 0;
    if (h === this.#leaderId && leader === this.#leading) return;
    this.#leaderId = h;
    if (leader && !this.#leading) {
      this.#carryOn([]);
      this.#pending = [];
      this.#followers.clear();
      this.#last = /* @__PURE__ */ new Map();
      for (const id of this.#c.others()) if (this.#c.plays(id)) app.join?.(id);
    }
    if (!leader) {
      this.#ring.length = 0;
      this.#rseq.fill(-1);
      this.#newest = -1;
      this.#world = null;
      this.#past.clear();
    }
    this.#mine = null;
    this.#leading = leader;
    app.simulate?.(leader);
  }
  peer(id) {
    this.#left.delete(id);
    if (this.#leading && this.#c.plays(id)) this.#c.app.join?.(id);
  }
  leave(id) {
    this.#left.add(id);
    this.#followers.delete(id);
    if (this.#c.plays(id)) this.#c.app.leave?.(id);
  }
  message(from, type, r) {
    const net = this.#c.net;
    if (type === T.STATE && !this.#leading && net && from === net.leaderId) this.#receive(r);
    else if (type === T.INPUT && this.#leading) this.#input(from, r);
  }
  frame(_now, dt) {
    const t = this.#t;
    if (this.#stepping || !this.#leading) {
      t.add(dt);
      while (t.due) {
        t.take();
        this.#tick();
      }
    }
    if (!this.#leading) this.#draw(t.alpha);
    else if (this.#stepping) this.#c.app.draw?.(t.alpha);
    else if ((this.#since += dt) >= this.#every) {
      this.#since = Math.min(this.#since - this.#every, this.#every);
      this.#send();
    }
  }
  offline(gone) {
    const app = this.#c.app;
    if (!this.#leading) this.#carryOn(gone);
    else for (const id of gone) app.leave?.(id);
    this.#pending = [];
    this.#mine = null;
    this.#followers.clear();
    this.#leaderId = 0;
    this.#leading = true;
    app.simulate?.(true);
  }
  #tick() {
    const { app, net, me } = this.#c;
    if (this.#leading) {
      for (const [id, s] of this.#followers) {
        const q2 = s.queue;
        if (q2.length > BURST) q2.splice(0, q2.length - DEPTH);
        for (let n = q2.length > DEPTH ? 2 : 1; n > 0 && q2.length; n--) {
          const [seq, v] = q2.shift();
          s.applied = seq;
          app.control?.(id, v);
        }
      }
      if (app.input && this.#c.plays(me)) app.control?.(me, app.input());
      app.step?.(this.#t.ms / 1e3);
      if (net && ++this.#ticks >= this.#per) {
        this.#ticks = 0;
        this.#send();
      }
      return;
    }
    if (!net) return;
    const q = this.#inSeq = this.#inSeq + 1 & 65535, codec = this.#c.codec.input, plays = this.#c.plays(me);
    const m = net.begin().u8(this.#newest >= 0 ? 1 : 0);
    if (this.#newest >= 0) m.u16(this.#newest);
    if (this.#predicting) {
      codec.write(this.#w.reset(), app.input ? app.input() : null);
      this.#pending.push({ q, v: codec.read(this.#rd.set(this.#w.view())), b: this.#w.view().slice() });
      if (this.#pending.length > this.#keep) this.#pending.shift();
      const from = Math.max(0, this.#pending.length - REPEAT);
      m.u16(this.#pending[from].q).u8(this.#pending.length - from);
      for (let i = from; i < this.#pending.length; i++) m.raw(this.#pending[i].b);
    } else {
      const input = plays && app.input !== void 0;
      m.u16(q).u8(input ? 1 : 0);
      if (input) codec.write(m, app.input?.());
    }
    net.stream(LEADER, T.INPUT, m);
  }
  #send() {
    const { app, net } = this.#c;
    if (!net || !app.snapshot || !this.#c.others().length) return;
    const raw = app.snapshot() ?? {}, cur = /* @__PURE__ */ new Map(), w = this.#w, codec = this.#c.codec.state;
    for (const k of Object.keys(raw)) {
      const v = raw[k];
      if (v === void 0) continue;
      codec.write(w.reset(), v);
      const was = this.#last.get(k);
      cur.set(k, was && same(was.b, w) ? was : { b: w.view().slice(), v });
    }
    this.#last = cur;
    const seq = this.#seq = this.#seq + 1 & 65535, now = net.now(), at = seq % RING, full = this.#c.o.full ?? 1e4;
    for (const id of this.#c.others()) {
      let s = this.#followers.get(id);
      if (!s) this.#followers.set(id, s = new Follower());
      let view = cur;
      if (app.interest) {
        view = /* @__PURE__ */ new Map();
        for (const [k, e] of cur) if (app.interest(id, k, e.v)) view.set(k, e);
      }
      const a = s.ack, ok = a >= 0 && s.seqs[a % RING] === a && (seq - a & 65535) < WINDOW && now - s.full < full;
      const base = ok ? s.sent[a % RING] : void 0;
      if (!base) s.full = now;
      s.sent[at] = view;
      s.seqs[at] = seq;
      const applied = this.#predicts && s.applied >= 0;
      const m = net.begin().u8((base ? 1 : 0) | (applied ? 2 : 0)).u16(seq);
      if (base) m.u16(a);
      m.f64(now);
      if (applied) m.u16(s.applied);
      let n = 0;
      for (const [k, e] of view) if (base?.get(k) !== e) n++;
      m.varint(n);
      for (const [k, e] of view) if (base?.get(k) !== e) m.str(k).bytes(e.b);
      const gone = base ? [...base.keys()].filter((k) => !view.has(k)) : [];
      m.varint(gone.length);
      for (const k of gone) m.str(k);
      net.stream(id, T.STATE, m);
    }
  }
  #receive(r) {
    const f = r.u8(), seq = r.u16(), b = f & 1 ? r.u16() : -1, t = r.f64(), applied = f & 2 ? r.u16() : -1;
    if (this.#newest >= 0 && !seqNewer(seq, this.#newest)) return;
    const base = b >= 0 ? this.#ring[b % RING] : void 0;
    if (b >= 0 && (!base || this.#rseq[b % RING] !== b)) return;
    const world = new Map(base), codec = this.#c.codec.state;
    for (let n = r.varint(); n > 0 && !r.overrun; n--) {
      const k = r.str(), bytes = r.bytes().slice();
      world.set(k, { b: bytes, v: codec.read(this.#rd.set(bytes)) });
    }
    for (let n = r.varint(); n > 0 && !r.overrun; n--) world.delete(r.str());
    if (r.overrun) return;
    this.#ring[seq % RING] = world;
    this.#rseq[seq % RING] = seq;
    this.#newest = seq;
    this.#world = world;
    this.#fresh = true;
    this.#past.push(t, world);
    while (applied >= 0 && this.#pending.length && !seqNewer(this.#pending[0].q, applied)) this.#pending.shift();
  }
  #input(from, r) {
    let s = this.#followers.get(from);
    if (!s) this.#followers.set(from, s = new Follower());
    if (r.u8() & 1) {
      const a = r.u16();
      if (s.ack < 0 || seqNewer(a, s.ack)) s.ack = a;
    }
    if (!this.#c.plays(from)) return;
    let q = r.u16();
    const codec = this.#c.codec.input;
    for (let n = r.u8(); n > 0; n--, q = q + 1 & 65535) {
      const v = codec.read(r);
      if (r.overrun) return;
      if (s.last >= 0 && !seqNewer(q, s.last)) continue;
      s.last = q;
      if (this.#stepping) s.queue.push([q, v]);
      else this.#c.app.control?.(from, v);
    }
  }
  /**
   * Restores the newest state in, with this screen's own member where it predicted it, then takes out the members
   * who aren't in the space any more.
   */
  #carryOn(gone) {
    if (!this.#world) return;
    const app = this.#c.app, view = values(this.#world), m = this.#mine?.seq === this.#newest ? this.#mine : null;
    if (this.#predicting && m) view.set(this.#key(), m.b);
    app.restore?.(Object.fromEntries(view));
    if (this.#predicting && !m) for (const p of this.#pending) app.predict?.(p.v, this.#t.ms / 1e3);
    for (const id of /* @__PURE__ */ new Set([...this.#left, ...gone])) app.leave?.(id);
  }
  /** Each frame while following: the others in the past (blended when the app can), this screen's own member now. */
  #draw(alpha) {
    const { app, net } = this.#c;
    if (!net || !this.#world || !app.restore) return;
    if (!app.blend && !this.#predicting) {
      if (this.#fresh) app.restore(Object.fromEntries(values(this.#world)));
      this.#fresh = false;
      return;
    }
    const at = app.blend ? this.#past.sample(net.now() - (this.#c.o.smooth ?? 1.5 * this.#every + 2 * net.jitter)) : null;
    const view = at ? this.#blend(at) : values(this.#world);
    if (this.#predicting) this.#own(view, alpha);
    else app.restore(Object.fromEntries(view));
  }
  #blend(at) {
    const out = /* @__PURE__ */ new Map(), app = this.#c.app;
    for (const [k, e] of at.b) {
      const a = at.a.get(k);
      out.set(k, a && a !== e && at.t < 1 && app.blend ? app.blend(a.v, e.v, at.t, k) : e.v);
    }
    return out;
  }
  #key() {
    const { app, me } = this.#c;
    return app.member ? app.member(me) : "p" + me;
  }
  /**
   * predict: restores view with this screen's own member as the newest state has it and the inputs the leader hasn't
   * applied yet played on top, drawn between its last two ticks (blend, at alpha). Each input is played once on a
   * state: until the next state comes, a new tick plays on from where the last one left the member.
   */
  #own(view, alpha) {
    const app = this.#c.app, k = this.#key(), leader = this.#world?.get(k), p = this.#pending, dt = this.#t.ms / 1e3;
    const show = (own) => {
      if (own !== void 0) view.set(k, own);
      app.restore?.(Object.fromEntries(view));
    };
    if (!leader || !app.snapshot) {
      show(leader?.v);
      for (const x of p) app.predict?.(x.v, dt);
      return;
    }
    const m = this.#mine?.seq === this.#newest ? this.#mine : null;
    const from = m ? p.findIndex((x) => m.q < 0 || seqNewer(x.q, m.q)) : 0;
    let a = m ? m.a : leader.v, b = m ? m.b : leader.v;
    if (from >= 0 && from < p.length) {
      show(b);
      for (let i = from; i < p.length; i++) {
        if (i === p.length - 1) a = i > from ? this.#copy(k) : b;
        app.predict?.(p[i].v, dt);
      }
      b = this.#copy(k);
      if (a === void 0 || b === void 0) {
        this.#mine = null;
        return;
      }
    }
    this.#mine = { seq: this.#newest, q: p.at(-1)?.q ?? -1, a, b };
    show(app.blend && a !== b ? app.blend(a, b, alpha, k) : b);
  }
  /** The app's entity k as it is now, through the state's codec, as a state would bring it. */
  #copy(k) {
    const v = this.#c.app.snapshot?.()?.[k], codec = this.#c.codec.state;
    if (v === void 0) return void 0;
    codec.write(this.#w.reset(), v);
    return codec.read(this.#rd.set(this.#w.view()));
  }
};

// web/net/sync.ts
var MODES = ["snapshot", "predict", "actions", "events", "lockstep"];
function sync(hooks, options = {}) {
  return new Sync(hooks, options);
}
function loop(fn) {
  const raf = env.requestAnimationFrame;
  let on = true, gen = 0, timer = null;
  const run = (g2) => (time) => {
    if (!on || g2 !== gen) return;
    gen++;
    env.clearTimeout(timer);
    try {
      fn(typeof time === "number" ? time : clock());
    } catch (error) {
      report(error);
    }
    next();
  };
  const next = () => {
    raf?.(run(gen));
    timer = env.setTimeout(run(gen), raf ? 100 : 16);
  };
  next();
  return () => {
    on = false;
    env.clearTimeout(timer);
  };
}
var namesSpace = (href) => /[#&]skalet\.space=/.test(href);
var Sync = class extends Emitter2 {
  mode;
  codec;
  ready;
  net = null;
  id = 1;
  leader = true;
  #settle = () => {
  };
  #m;
  #ch = null;
  #seated = false;
  /** Who takes part, of the members seen: kept past a member's leave, for the modes to handle it. */
  #plays = /* @__PURE__ */ new Map();
  #timer = null;
  #hide = null;
  #unhook = null;
  #end;
  #last = clock();
  app;
  o;
  constructor(app, o) {
    super();
    this.app = app;
    this.o = o;
    this.mode = o.mode ?? "snapshot";
    if (!MODES.includes(this.mode)) throw new RangeError("@skalet/net: sync() modes are " + MODES.join(", "));
    const base = o.json ? json : pack, drawn = o.f32 && !o.json && (this.mode === "snapshot" || this.mode === "predict") ? pack32 : base;
    this.codec = { state: o.codecs?.state ?? drawn, input: o.codecs?.input ?? drawn, action: o.codecs?.action ?? base };
    this.ready = new Promise((resolve) => {
      this.#settle = resolve;
    });
    app.me?.(1);
    if (this.mode === "lockstep") this.#m = new Lockstep(this);
    else if (this.mode === "actions" || this.mode === "events") this.#m = new Log(this, this.mode === "events");
    else this.#m = new Snapshots(this, this.mode === "predict");
    this.#end = loop((now) => {
      const dt = Math.min(Math.max(now - this.#last, 0), 1e3);
      this.#last = Math.max(this.#last, now);
      this.#m.frame(now, dt);
    });
    this.#join();
  }
  get me() {
    return this.id;
  }
  isLeader() {
    return this.leader;
  }
  others() {
    const net = this.net;
    if (!net) return [];
    return [...net.peers.keys()].filter((id) => id !== RULES && id !== net.id).sort((a, b) => a - b);
  }
  plays(id) {
    const net = this.net;
    if (!net || !this.#seated) return true;
    const member = net.member(id);
    if (member) return member.role === "participant" && member.kind === "person";
    return this.#plays.get(id) ?? false;
  }
  drift(member, tick) {
    this.emit("drift", member, tick);
  }
  act(action) {
    if (!this.#m.act) throw new RangeError("@skalet/net: act() is for the actions and events modes");
    if (!this.plays(this.id)) return;
    this.#m.act(action);
  }
  send(channel, value, to) {
    this.#ch?.send(channel, value, to);
  }
  stream(channel, value, to) {
    this.#ch?.stream(channel, value, to);
  }
  leave() {
    this.net?.close();
  }
  stop() {
    this.leave();
    this.#end();
    this.#hide?.();
  }
  #join() {
    const o = this.o, search = env.location?.search ?? "", given = o.space;
    const href = o.join?.link ?? env.location?.href ?? "";
    if (given ? given.local : o.join?.via !== "parent" && !namesSpace(href)) {
      this.#settle(false);
      return;
    }
    const asked = { ...typeof o.net === "string" ? netParams("?net=" + o.net) : o.net, ...netParams(search) };
    let sim, net;
    try {
      if (!given && troubled(asked)) sim = netsim(asked, o.join?.WebSocket);
      net = this.net = connect(given ? { space: given } : { ...o.join, ...sim ? { WebSocket: sim } : {} });
    } catch (error) {
      report(error);
      this.#settle(false);
      return;
    }
    if (!o.keepMember) {
      const bye = () => this.leave();
      env.addEventListener?.("pagehide", bye);
      this.#unhook = () => env.removeEventListener?.("pagehide", bye);
    }
    const names = o.channels ?? [];
    if (names.length) {
      const ch = this.#ch = channels(net, names, { first: CHANNELS, codec: this.codec.action });
      for (const name of names) ch.on(name, (value, from) => this.emit("message", name, value, from));
    }
    if (asked.stats) {
      const line = () => this.mode + " " + (this.leader ? "leader" : "member") + " " + this.id + (sim ? "  lost " + sim.lost : "");
      this.#hide = overlay(net, line);
    }
    this.#timer = env.setTimeout(() => {
      if (!this.#seated) net.close();
    }, o.timeout ?? 1e4);
    const role = () => {
      this.leader = net.isLeader();
      this.#m.role();
    };
    net.on("open", () => {
      env.clearTimeout(this.#timer);
      if (net.space?.local) {
        net.close();
        return;
      }
      const prev = this.id;
      this.id = net.id;
      this.leader = net.isLeader();
      this.#seated = true;
      for (const id of net.peers.keys()) this.#plays.set(id, this.plays(id));
      this.app.me?.(net.id);
      this.#m.online(prev);
      this.#settle(true);
      this.emit("online", net.id, net.leaderId);
    });
    net.on("leader", () => {
      role();
      this.emit("leader", this.leader);
    });
    net.on("resume", role);
    net.on("peer", (id) => {
      this.#plays.set(id, this.plays(id));
      this.#m.peer(id);
    });
    net.on("leave", (id) => {
      this.#m.leave(id);
      this.#plays.delete(id);
    });
    net.on("away", (id) => this.emit("away", id));
    net.on("back", (id) => this.emit("back", id));
    net.on("message", (from, channel, r) => {
      if (channel < CHANNELS) this.#m.message(from, channel, r);
    });
    net.on("close", (reason, message) => {
      env.clearTimeout(this.#timer);
      const gone = this.others();
      this.net = null;
      this.#ch = null;
      this.leader = true;
      if (this.#seated) this.#m.offline(gone);
      this.#seated = false;
      this.#hide?.();
      this.#hide = null;
      this.#unhook?.();
      this.#unhook = null;
      this.#settle(false);
      this.emit("offline", reason, message);
    });
  }
};
export {
  ALL,
  CHANNELS as FIRST_CHANNEL,
  Interp,
  LEADER,
  LIMITS,
  MAX_CHANNEL,
  MAX_MEMBER,
  RULES,
  Reader,
  Writer,
  channels,
  clock,
  connect,
  json,
  lerp,
  members,
  netParams,
  netsim,
  overlay,
  pack,
  pack32,
  seqNewer,
  seqOk,
  sync
};
/*! @skalet/net is zirbel-net, moved. Its licence, as in LICENSE beside this file:

   MIT License

   Copyright (c) 2026 The zirbel authors

   Permission is hereby granted, free of charge, to any person obtaining a copy
   of this software and associated documentation files (the "Software"), to deal
   in the Software without restriction, including without limitation the rights
   to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
   copies of the Software, and to permit persons to whom the Software is
   furnished to do so, subject to the following conditions:

   The above copyright notice and this permission notice shall be included in all
   copies or substantial portions of the Software.

   THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
   IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
   FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
   AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
   LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
   OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
   SOFTWARE.
 */

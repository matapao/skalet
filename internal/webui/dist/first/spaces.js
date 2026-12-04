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
var env = { ...browser };
function randomHex(n) {
  const bytes = crypto.getRandomValues(new Uint8Array(n));
  let s = "";
  for (const b of bytes) s += (b + 256).toString(16).slice(1);
  return s;
}
function report(error) {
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
  return new SpaceError("protocol", "Spaces: Skalet sent a " + what + " this client cannot read.");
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
    const url = new URL(frame.src ?? "", env.location()?.href);
    if (url.protocol === "http:" || url.protocol === "https:") return { expect: url.origin, target: url.origin };
  } catch {
  }
  return { expect: null, target: "*" };
}
function bridge(frame, space, options = {}) {
  const win = env.window();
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
    space.on("members", (members) => post({ t: "members", members })),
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
        report(error);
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
  const first = env.location()?.ancestorOrigins?.[0];
  return first && first !== "null" ? first : "*";
}
function joinViaParent() {
  const win = env.window(), parent = win?.parent, Channel = env.MessageChannel();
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
        report(error);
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
    return { time: typeof r?.time === "number" ? r.time : env.now(), rtt: typeof r?.rtt === "number" ? r.rtt : 0 };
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
        const members = readMembers(m.members);
        if (members) {
          this.members = members;
          this.#events.emit("members", members);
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
  const loc = env.location();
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
  if (env.location()?.host) return path;
  const o = origin(link);
  return o.protocol + "//" + o.host + path;
}
var key = (space) => "skalet.space." + space;
function loadToken(space) {
  try {
    return env.storage()?.getItem(key(space)) ?? null;
  } catch {
    return null;
  }
}
function saveToken(space, token) {
  try {
    env.storage()?.setItem(key(space), token);
  } catch {
  }
}
function clearToken(space) {
  try {
    env.storage()?.removeItem(key(space));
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
  const fetch = env.fetch();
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
function frameSecret() {
  try {
    return env.storage()?.getItem("skalet-frame") ?? null;
  } catch {
    return null;
  }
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
  const url = httpUrl(PATH, env.location()?.href ?? ""), frame = url.startsWith("/") ? frameSecret() : null;
  const r = record(
    await call(url, {
      method: "POST",
      headers: { "content-type": "application/json", ...frame ? { "x-skalet-frame": frame } : {} },
      body: JSON.stringify(body)
    })
  );
  if (!r || typeof r.space !== "string" || !SPACE_ID.test(r.space) || typeof r.link !== "string") {
    throw new SpaceError("protocol", "Spaces: Skalet sent an answer this client cannot read.");
  }
  return { space: r.space, link: r.link, ...typeof r.code === "string" ? { code: r.code } : {} };
}
async function info(options = {}) {
  const link = parseLink(options.link ?? env.location()?.href ?? "");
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
    throw new SpaceError("protocol", "Spaces: Skalet sent an answer this client cannot read.");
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
          report(error);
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
    return Promise.resolve({ time: env.now(), rtt: 0 });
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
    const now = env.clock(), rtt = Math.max(0, now - sent);
    this.#sample = { at: now, time: time + rtt / 2, rtt };
  }
  now() {
    const s = this.#sample;
    return { time: s.time + (env.clock() - s.at), rtt: s.rtt };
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
    this.lastRx = env.clock();
    const ws = new WS(url, binary ? [SUBPROTOCOL.bin, SUBPROTOCOL.json] : [SUBPROTOCOL.json]);
    this.ws = ws;
    ws.binaryType = "arraybuffer";
    ws.onopen = () => {
      if (!this.#closed) on.open(this);
    };
    ws.onmessage = (event) => {
      if (this.#closed) return;
      this.lastRx = env.clock();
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
    const id = this.#next++, sent = env.clock();
    const timer = setTimeout(() => {
      if (this.#pending.has(id) && this.lastRx <= sent) this.close(GAVE_UP, "Skalet stopped answering.");
    }, ANSWER_MS);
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
    const WS = options.WebSocket ?? env.WebSocket();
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
    space.#unwake = env.wake(() => space.#wake());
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
      const t = env.clock();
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
          const sent = env.clock();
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
        const members = readMembers(p.members);
        if (members) this.#setMembers(members);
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
    const members = readMembers(p.members);
    if (members) this.#setMembers(members);
    this.state = p.state ?? null;
    this.#first?.resolve();
    this.#first = null;
    this.#events.emit("state", this.state, { tick: this.#tick, ack: this.#ack });
  }
  #setMembers(members) {
    if (JSON.stringify(members) === JSON.stringify(this.members)) return;
    this.members = members;
    this.#events.emit("members", members);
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
  const link = parseLink(options.link ?? env.location()?.href ?? "");
  if (!link.space) return new LocalSpace(options);
  return RemoteSpace.join(link, options);
}
var spaces = Object.freeze({ join, open, info, bridge });
export {
  SpaceError,
  spaces
};

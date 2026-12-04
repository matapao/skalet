// web/browser/host.ts
var FRAME = "skalet-frame";
function frameSecret() {
  try {
    return globalThis.sessionStorage?.getItem(FRAME) ?? null;
  } catch {
    return null;
  }
}
function hostFetch(path, init = {}) {
  const headers = new Headers(init.headers);
  const secret = frameSecret();
  if (secret) headers.set("X-Skalet-Frame", secret);
  return fetch(path, { ...init, headers, redirect: "error" });
}
async function refusal(response, fallback) {
  const text = (await response.text().catch(() => "")).trim();
  let detail = text;
  try {
    detail = Reflect.get(JSON.parse(text), "error");
  } catch {
  }
  return typeof detail === "string" && detail ? detail : fallback;
}

// web/browser/connections.ts
function connectionClient(url) {
  async function send(path, body, signal) {
    const response = await hostFetch(url + path, {
      method: "POST",
      cache: "no-store",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(body),
      ...signal ? { signal } : {}
    });
    if (!response.ok)
      throw Object.assign(new Error(await refusal(response, "Skalet could not change the connection.")), { status: response.status });
    return response;
  }
  const at = (id, path = "") => "/" + encodeURIComponent(id) + path;
  const list = async (signal) => {
    const response = await hostFetch(url, { cache: "no-store", ...signal ? { signal } : {} });
    if (!response.ok) throw new Error(await refusal(response, "Skalet could not list this app\u2019s connections."));
    return (await response.json()).connections;
  };
  return {
    list,
    add: async (connection, signal) => await (await send("", connection, signal)).json(),
    change: async (id, revision, action, signal) => void await send(at(id), { revision, action }, signal),
    inputs: async (id, revision, values, signal) => await (await send(at(id, "/inputs"), { revision, values }, signal)).json(),
    signIn: async (id, revision, signal) => (await (await send(at(id, "/sign-in"), { revision }, signal)).json()).url,
    client: async (id, revision, client, signal) => await (await send(at(id, "/client"), { revision, redirectHost: "127.0.0.1", ...client }, signal)).json(),
    rules: async (id, revision, change, signal) => void await send(at(id, "/rules"), { revision, ...change }, signal),
    rule: async (id, revision, tool, rule, signal) => void await send(at(id, "/rules"), { revision, rules: { [tool]: rule } }, signal),
    update: async (id, revision, api, signal) => await (await send(at(id, "/update"), { revision, api }, signal)).json(),
    bearer: async (id, revision, bearer, signal) => await (await send(at(id, "/bearer"), { revision, bearer }, signal)).json(),
    async signedIn(id, options = {}) {
      for (; ; ) {
        options.signal?.throwIfAborted();
        const connection = (await list(options.signal)).find((c) => c.id === id);
        if (!connection) throw new Error("This app has no connection " + id + ".");
        if (!connection.signingIn) {
          if (connection.hasSignIn && !connection.signInError) return connection;
          throw new Error(connection.signInError ?? "The sign-in ended without a token: begin it again.");
        }
        options.signal?.throwIfAborted();
        await new Promise((resolve, reject) => {
          const timer = setTimeout(resolve, options.every ?? 2e3);
          options.signal?.addEventListener("abort", () => (clearTimeout(timer), reject(options.signal?.reason)), { once: true });
        });
      }
    }
  };
}

// web/browser/connectors.ts
function connectorClient(url) {
  const headers = { "content-type": "application/json" };
  async function request(init, address = url) {
    const response = await hostFetch(address, { ...init, headers });
    if (init.method === "POST" && response.status === 409)
      throw Object.assign(new Error("Skalet declined the connector call before dispatch."), { delivery: "not-sent" });
    if (response.status === 502) {
      const failure = await response.json().catch(() => ({}));
      if (failure.providerError)
        throw Object.assign(new Error(failure.error ?? "The connection\u2019s server answered with an error."), {
          providerError: failure.providerError
        });
    }
    if (!response.ok) throw new Error("The gateway could not complete the request.");
    return response;
  }
  function query(connection, revision) {
    return "?" + new URLSearchParams(revision ? { connection, revision } : { connection }).toString();
  }
  async function asking(address, body, signal, answer) {
    let sent = answer ? { ...body, ask: true } : body;
    for (; ; ) {
      const response = await request({ method: "POST", body: JSON.stringify(sent), ...signal ? { signal } : {} }, address);
      const reply = await response.json();
      const question = reply.inputRequests?.elicitation;
      if (!answer || reply.resultType !== "input_required" || !question) return reply;
      const given = await answer(question, signal);
      sent = { ...body, requestState: reply.requestState, inputResponses: { elicitation: given } };
    }
  }
  return {
    async resolve(endpoint, kind, signal) {
      const query2 = new URLSearchParams({ endpoint, kind });
      const response = await request(signal ? { signal } : {}, url + "?" + query2.toString());
      return await response.json();
    },
    async list(signal) {
      const response = await request(signal ? { signal } : {});
      return (await response.json()).tools;
    },
    async call(name, args, signal, revision, answer) {
      return asking(url, { name, arguments: args, revision }, signal, answer);
    },
    async resources(connection, options = {}) {
      const { signal } = options;
      const response = await request(signal ? { signal } : {}, url + "/resources" + query(connection, options.revision));
      return await response.json();
    },
    async read(connection, uri, options = {}) {
      const body = { connection, uri, revision: options.revision };
      return asking(url + "/read", body, options.signal, options.answer);
    },
    async prompts(connection, options = {}) {
      const { signal } = options;
      const response = await request(signal ? { signal } : {}, url + "/prompts" + query(connection, options.revision));
      return (await response.json()).prompts;
    },
    async prompt(connection, name, args, options = {}) {
      const body = { connection, name, revision: options.revision, ...args ? { arguments: args } : {} };
      return asking(url + "/prompt", body, options.signal, options.answer);
    }
  };
}

// web/browser/held.ts
function heldClient(url) {
  async function send(path, body, signal) {
    const response = await hostFetch(url + path, {
      method: "POST",
      cache: "no-store",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(body),
      ...signal ? { signal } : {}
    });
    const reply = await response.json().catch(() => ({}));
    if (!response.ok || !reply.call)
      throw Object.assign(new Error(reply.error ?? "Skalet could not record the held call."), {
        status: response.status,
        ...reply.call ? { call: reply.call } : {}
      });
    return reply.call;
  }
  return {
    async list(options, signal) {
      const query = options?.folder ? "?" + new URLSearchParams({ folder: options.folder }).toString() : "";
      const response = await hostFetch(url + query, { cache: "no-store", ...signal ? { signal } : {} });
      if (!response.ok) throw new Error("Skalet could not list the held calls.");
      return (await response.json()).calls;
    },
    hold: (request, signal) => send("", request, signal),
    decide: (id, verdict, options, signal) => send("/decision", { id, approve: verdict === "approve", ...options?.sent ? { sent: options.sent } : {} }, signal),
    settle: (id, arrived, signal) => send("/settle", { id, arrived }, signal)
  };
}

// web/browser/resources.ts
function resourceClient(url) {
  async function send(query, headers, body, signal) {
    const response = await hostFetch(url + "?" + new URLSearchParams(query).toString(), {
      method: "POST",
      cache: "no-store",
      headers,
      ...body === void 0 ? {} : { body },
      ...signal ? { signal } : {}
    });
    if (response.headers.get("x-skalet-resource-response") !== "1") {
      const reason = (await response.text().catch(() => "")).trim();
      throw Object.assign(new Error(reason || "Skalet refused the resource request."), { status: response.status });
    }
    return response;
  }
  return {
    async list(signal) {
      const response = await hostFetch(url, { cache: "no-store", ...signal ? { signal } : {} });
      if (!response.ok) throw new Error("Skalet could not list the resources granted to this app.");
      return (await response.json()).resources;
    },
    fetch(name, request, signal) {
      const headers = {
        "x-skalet-upstream-url": request.url,
        "x-skalet-upstream-method": request.method
      };
      if (request.signature) headers["x-skalet-upstream-signature"] = request.signature;
      if (request.contentType) headers["content-type"] = request.contentType;
      return send({ name, op: "fetch" }, headers, request.body, signal);
    },
    folder(name, op, path, body, signal) {
      return send({ name, op, path }, {}, body, signal);
    }
  };
}

// web/browser/session.ts
function sessionClient(url) {
  const headers = { "content-type": "application/json" };
  async function call(init) {
    const response = await hostFetch(url, { ...init, headers });
    if (!response.ok) throw new Error(await refusal(response, "The session could not start."));
    return response;
  }
  async function folderRefused(response, fallback) {
    return Object.assign(new Error(await refusal(response, fallback)), { status: response.status });
  }
  return {
    async sessionInfo(signal) {
      const response = await call(signal ? { signal } : {});
      return await response.json();
    },
    async folderFiles(folder, op, path, body, signal) {
      const changes = op === "write" || op === "mkdir";
      const response = await hostFetch(url + "?" + new URLSearchParams({ folder, op, path }).toString(), {
        cache: "no-store",
        ...changes ? { method: "POST", body: body ?? "" } : {},
        ...signal ? { signal } : {}
      });
      if (!response.ok) throw await folderRefused(response, "Skalet could not reach the folder.");
      return response;
    },
    async removeFolder(folder, signal) {
      const response = await hostFetch(url + "?" + new URLSearchParams({ folder }).toString(), {
        method: "DELETE",
        ...signal ? { signal } : {}
      });
      if (!response.ok) throw await folderRefused(response, "Skalet could not remove the folder.");
    },
    async runSession(request, signal, onSession) {
      const { functions, onEvent, ...rest } = request;
      const offered = functions?.map(({ answer: _, ...spec }) => spec);
      const body = JSON.stringify(offered?.length ? { ...rest, functions: offered } : rest);
      const response = await call({ method: "POST", body, ...signal ? { signal } : {} });
      const answer = async (fields) => {
        const fn = functions?.find((f) => f.name === fields.name);
        let reply;
        try {
          if (!fn) throw new Error("This turn offers no such function.");
          const args = fields.arguments && typeof fields.arguments === "object" ? fields.arguments : {};
          const call2 = typeof fields.ask === "string" ? { ask: fields.ask } : {};
          reply = { result: await fn.answer(args, signal, call2) ?? null };
        } catch (err) {
          reply = { error: err instanceof Error && err.message || "The app could not answer." };
        }
        await hostFetch(url + "/answer", {
          method: "POST",
          headers,
          body: JSON.stringify({ id: fields.id, ...reply })
        }).catch(() => void 0);
      };
      if (!response.body) throw new Error("The session ended without a result.");
      const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
      let session;
      let buffered = "";
      try {
        for (; ; ) {
          const part = await reader.read();
          if (part.done) throw new Error("The session ended without a result.");
          buffered += part.value;
          let from = Math.max(0, buffered.length - part.value.length - 1);
          let next;
          while ((next = buffered.indexOf("\n\n", from)) >= 0) {
            const event = buffered.slice(0, next);
            buffered = buffered.slice(next + 2);
            from = 0;
            const lines = event.split("\n");
            const kind = lines.find((line) => line.startsWith("event:"))?.slice(6).trim();
            if (!kind) continue;
            const data = JSON.parse(
              lines.filter((line) => line.startsWith("data:")).map((line) => line.slice(5)).join("\n")
            );
            if (!data || typeof data !== "object") throw new Error("Invalid session event.");
            const fields = data;
            if (kind === "call" && typeof fields.id === "string") void answer(fields);
            if (kind !== "call") onEvent?.(kind, fields);
            if (kind === "session" && typeof fields.session === "string" && fields.session !== session) {
              session = fields.session;
              onSession?.(session);
            }
            if (kind === "done" && typeof fields.ok === "boolean" && typeof fields.text === "string") {
              return {
                ok: fields.ok,
                text: fields.text,
                ...session ? { session } : {},
                ...typeof fields.error === "string" ? { error: fields.error } : {},
                ...fields.cancelled === true ? { cancelled: true } : {}
              };
            }
          }
        }
      } finally {
        await reader.cancel();
      }
    }
  };
}

// web/browser/index.ts
var host = "/.skalet/host";
var connectors = connectorClient(host + "/connectors");
var connections = connectionClient(host + "/connections");
var { sessionInfo, runSession, folderFiles, removeFolder } = sessionClient(host + "/session");
var resources = resourceClient(host + "/resources");
var held = heldClient(host + "/held");
function revisionOf(response) {
  const revision = response.headers.get("etag");
  if (!revision) throw new Error("Skalet returned no app state revision.");
  return revision;
}
async function listeners(signal) {
  const response = await hostFetch(host + "/listeners", { cache: "no-store", ...signal ? { signal } : {} });
  if (!response.ok) throw new Error("Skalet could not list this app\u2019s listeners.");
  return (await response.json()).listeners;
}
async function loadState() {
  const response = await hostFetch(host + "/state", { cache: "no-store" });
  if (!response.ok) throw new Error("Skalet could not load app state.");
  return { value: await response.json(), revision: revisionOf(response) };
}
async function saveState(value, revision) {
  const response = await hostFetch(host + "/state", {
    method: "PUT",
    headers: { "Content-Type": "application/json", "If-Match": revision },
    body: JSON.stringify(value)
  });
  if (response.status === 412) throw new Error("App state changed in another window. Reload before saving.");
  if (!response.ok) throw new Error("Skalet could not save app state.");
  return revisionOf(response);
}
export {
  connections,
  connectors,
  folderFiles,
  held,
  listeners,
  loadState,
  removeFolder,
  resources,
  runSession,
  saveState,
  sessionInfo
};

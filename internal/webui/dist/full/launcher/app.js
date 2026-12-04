// web/shared/dom.ts
function el(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  for (const [name, value] of Object.entries(props)) if (value !== void 0) node.setAttribute(name, value);
  for (const child of children) if (child) node.append(child);
  return node;
}
function byId(id) {
  const node = document.getElementById(id);
  if (!node) throw new Error("The page has no #" + id + ".");
  return node;
}
function showError(error) {
  const status = document.getElementById("status");
  const message = error instanceof Error ? error.message : String(error);
  if (status) status.textContent = message;
  else console.error(message);
}
function dialogById(id) {
  const node = byId(id);
  if (!(node instanceof HTMLDialogElement)) throw new Error("#" + id + " is not a dialog.");
  return node;
}

// web/shared/browser.ts
var KEY = "skalet-browser-access";
var INSTALL = "skalet-pwa-install";
var memoryGrant = null;
function read(key, kept = "localStorage") {
  try {
    return globalThis[kept]?.getItem(key) ?? null;
  } catch {
    return null;
  }
}
function save(key, value, kept = "localStorage") {
  try {
    globalThis[kept]?.setItem(key, value);
  } catch {
  }
}
function ownerFetch(path, init = {}) {
  const headers = new Headers(init.headers);
  const token = memoryGrant ?? read(KEY, "sessionStorage") ?? read(KEY);
  if (token && path.startsWith("/api/") && !path.includes("\\")) headers.set("X-Skalet-Browser", token);
  return fetch(path, { ...init, headers, redirect: "error" });
}
function json(body) {
  return {
    method: "POST",
    redirect: "error",
    headers: { "content-type": "application/json" },
    body: JSON.stringify(body)
  };
}
async function useTicket(ticket, kept = "localStorage") {
  return accept(await fetch("/api/browser/redeem", json({ ticket })), kept);
}
async function accept(response, kept = "localStorage") {
  if (!response.ok) return false;
  const { credential } = await response.json();
  memoryGrant = credential;
  save(KEY, credential, kept);
  return true;
}
async function browserReady() {
  const fragment2 = new URLSearchParams(location.hash.slice(1));
  const ticket = fragment2.get("ticket"), selector = fragment2.get("install");
  if (ticket || selector) history.replaceState(null, "", location.pathname + location.search);
  if (ticket) await useTicket(ticket, fragment2.get("tab") === "1" ? "sessionStorage" : "localStorage");
  const status = async () => {
    const response = await ownerFetch("/api/browser/status");
    return response.ok ? await response.json() : { ready: false, managed: false };
  };
  let state = await status();
  if (selector && !state.ready && await accept(await fetch("/api/browser/install/redeem", json({ selector }))))
    state = await status();
  if (state.ready && state.managed && !matchMedia("(display-mode: standalone)").matches) {
    const manifest = document.querySelector("link[rel=manifest]");
    if (manifest) {
      const response = await ownerFetch("/api/browser/install/prepare", json({ selector: read(INSTALL) ?? "" }));
      if (response.ok) {
        const result = await response.json();
        save(INSTALL, result.selector);
        manifest.href = "/launcher/manifest.webmanifest?install=" + encodeURIComponent(result.selector);
      }
    }
  }
  return state.ready;
}

// web/launcher/views.ts
var PREFIX = "skalet.kept-view.";
var field = (v, k) => v && typeof v === "object" ? Reflect.get(v, k) : void 0;
var title = (s) => typeof s === "string" && s.trim() !== "" && Array.from(s).length <= 100;
function readView(input) {
  const name = field(input, "title");
  const panes2 = field(input, "panes");
  if (!title(name) || !Array.isArray(panes2) || panes2.length < 1 || panes2.length > 4) return void 0;
  const result = { title: name, panes: [] };
  for (const pane of panes2) {
    const heading = field(pane, "title"), html = field(pane, "html");
    if (!title(heading) || typeof html !== "string" || !html.trim() || html.length > 262144 || Array.from(html).length > 131072)
      return void 0;
    result.panes.push({ title: heading, html });
  }
  return result;
}
function savedViews(storage) {
  const views2 = /* @__PURE__ */ new Map();
  for (let i = 0; i < storage.length; i++) {
    const key = storage.key(i);
    if (!key?.startsWith(PREFIX)) continue;
    try {
      const view = readView(JSON.parse(storage.getItem(key) ?? "null"));
      if (view) views2.set(key.slice(PREFIX.length), view);
    } catch {
    }
  }
  return views2;
}
function keepView(storage, id, view) {
  if (view) storage.setItem(PREFIX + id, JSON.stringify(view));
  else storage.removeItem(PREFIX + id);
}
function keptMenuEntries() {
  return Array.from(document.querySelectorAll("#saved-views button[data-view]"));
}

// web/launcher/workspace-store.ts
var LEGACY = "skalet-workspace-v1";
var views = /* @__PURE__ */ new Map();
var keptViews = () => views;
var revision = 0;
var legacy;
function apply(state) {
  revision = state.revision;
  views.clear();
  for (const [id, value] of Object.entries(state.views ?? {})) {
    const v = readView(value);
    if (v) views.set(id, v);
  }
}
async function workspaceReady() {
  const response = await ownerFetch("/api/workspace");
  if (!response.ok) throw new Error("The workspace could not be loaded.");
  const state = await response.json();
  apply(state);
  let storage;
  try {
    storage = localStorage;
  } catch {
    return;
  }
  if (!state.layout) {
    try {
      const value = storage.getItem(LEGACY);
      if (value) legacy = JSON.parse(value);
    } catch {
    }
  }
  for (const [id, v] of savedViews(storage)) {
    if (!views.has(id)) {
      try {
        await saveView(id, v);
      } catch {
        continue;
      }
    }
    keepView(storage, id, null);
  }
}
async function saveView(id, view) {
  const response = await ownerFetch(
    "/api/workspace/views/" + encodeURIComponent(id),
    view ? { method: "PUT", headers: { "content-type": "application/json" }, body: JSON.stringify(view) } : { method: "DELETE" }
  );
  if (!response.ok) throw new Error("Could not save the view.");
  if (view) views.set(id, view);
  else views.delete(id);
  document.dispatchEvent(new Event("skalet:saved-views"));
}
var edits = Promise.resolve();
var epoch = 0;
function editWorkspace(action2, show) {
  const queued = epoch;
  edits = edits.then(async () => {
    if (queued !== epoch) return;
    const send = (body) => ownerFetch("/api/workspace/actions", {
      method: "POST",
      headers: { "If-Match": JSON.stringify(String(revision)), "Content-Type": "application/json" },
      body: JSON.stringify(body)
    });
    let response = await send(legacy && action2.do === "boot" ? { ...action2, legacy } : action2);
    if (response.status === 409) {
      epoch++;
      apply(await response.json());
      response = await send({ scope: "workspace", do: "sync" });
    }
    if (!response.ok) throw new Error("The workspace layout could not be saved.");
    const state = await response.json();
    revision = state.revision;
    if (legacy) {
      legacy = void 0;
      try {
        localStorage.removeItem(LEGACY);
      } catch {
      }
    }
    show(state.layout);
  }).catch(() => {
    epoch++;
    document.dispatchEvent(new Event("skalet:layout-save-failed"));
  });
}

// web/shared/api.ts
var ApiError = class extends Error {
  status;
  constructor(status, message) {
    super(message);
    this.status = status;
  }
};
function readAnswer(status, text) {
  let value = null;
  try {
    value = text ? JSON.parse(text) : null;
  } catch {
    throw new ApiError(status, "Skalet sent an answer that is not JSON.");
  }
  if (status < 200 || status > 299) {
    const message = value && typeof value === "object" && "error" in value && typeof value.error === "string" ? value.error : "Skalet could not complete that request.";
    throw new ApiError(status, message);
  }
  return value;
}
async function api(path, body, method = body === void 0 ? "GET" : "POST") {
  const init = { method, headers: body === void 0 ? {} : { "content-type": "application/json" } };
  if (body !== void 0) init.body = JSON.stringify(body);
  const response = await ownerFetch(path, init);
  return readAnswer(response.status, await response.text());
}

// web/launcher/fragments.ts
async function fragment(path) {
  const response = await ownerFetch(path, { headers: { Accept: "text/vnd.skalet.fragment+html" } });
  const text = await response.text();
  if (!response.ok) readAnswer(response.status, text);
  if (response.status !== 204 && response.headers.get("Content-Type") !== "text/html; charset=utf-8")
    throw new Error("Skalet could not load this panel.");
  const template = document.createElement("template");
  template.innerHTML = text;
  return { content: template.content, headers: response.headers };
}

// web/launcher/app-status.ts
var shapeOf = (app) => JSON.stringify([
  app.id,
  app.name,
  app.version,
  app.description,
  app.icon,
  app.open,
  app.listeners.map((listener) => [listener.name, listener.audience, listener.url])
]);
function sameApps(before, after) {
  return before.length === after.length && before.every((app, at2) => shapeOf(app) === shapeOf(after[at2] ?? app));
}

// web/launcher/apps.ts
function hue(id) {
  let value = 0;
  for (const char of id) value = (value * 31 + (char.codePointAt(0) ?? 0)) % 360;
  return value;
}
var icons = /* @__PURE__ */ new Map();
function loadIcon(app) {
  const key = app.id + "@" + app.version;
  const known = icons.get(key);
  if (known) return known;
  const url = "/api/apps/" + encodeURIComponent(app.id) + "/icon";
  const loaded = ownerFetch(url).then(async (response) => {
    if (!response.ok) throw new Error("Icon unavailable");
    const blob = await response.blob();
    return await new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => typeof reader.result === "string" ? resolve(reader.result) : reject(new Error("Unreadable icon"));
      reader.onerror = () => reject(new Error("Unreadable icon"));
      reader.readAsDataURL(blob);
    });
  });
  icons.set(key, loaded);
  void loaded.catch(() => icons.delete(key));
  return loaded;
}
function icon(app) {
  const box = el("span", { class: "tile-icon", "aria-hidden": "true" });
  box.textContent = app.name.slice(0, 1).toUpperCase();
  box.style.setProperty("--hue", String(hue(app.id)));
  if (app.icon)
    void loadIcon(app).then(
      (src) => box.replaceChildren(el("img", { src, alt: "" })),
      () => void 0
    );
  return box;
}
var partActions = [];
function addAppActions(actions) {
  partActions.push(actions);
}
var installed = [];
var installedApps = () => installed;
var closeMenu;
document.addEventListener("click", () => closeMenu?.());
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape") closeMenu?.();
});
async function act(app, action2) {
  if (action2 === "remove" && confirm("Remove " + app.name + "? Its data is kept aside."))
    await api("/api/apps/" + encodeURIComponent(app.id), void 0, "DELETE");
}
function wire(list, tile, app) {
  tile.querySelector("[data-icon]").replaceWith(icon(app));
  tile.querySelector("a")?.addEventListener("click", () => document.dispatchEvent(new CustomEvent("skalet:opened", { detail: app.id })));
  const more = tile.querySelector(".more");
  more.onclick = (event) => {
    event.stopPropagation();
    const open = more.getAttribute("aria-expanded") === "true";
    closeMenu?.();
    if (open) return;
    const current = installed.find((a) => a.id === app.id) ?? app;
    const menu = tile.querySelector("template").content.cloneNode(true);
    const ul = menu.querySelector("ul");
    const run = (fn) => {
      closeMenu?.();
      void fn().then(() => renderApps(list)).catch(showError);
    };
    for (const item of ul.querySelectorAll("[data-action]"))
      item.onclick = () => run(() => act(current, item.dataset.action));
    for (const part of partActions)
      for (const action2 of part(current)) {
        const item = el("button", { role: "menuitem", type: "button" }, action2.label);
        item.onclick = () => run(action2.run);
        ul.lastElementChild?.before(el("li", { role: "none" }, item));
      }
    tile.append(ul);
    more.setAttribute("aria-expanded", "true");
    closeMenu = () => {
      ul.remove();
      more.setAttribute("aria-expanded", "false");
      closeMenu = void 0;
      more.focus();
    };
    ul.querySelector("button")?.focus();
  };
}
var generation = 0;
async function renderApps(list) {
  const id = ++generation;
  const { content } = await fragment("/api/apps");
  if (id !== generation) return;
  const rows = [...content.querySelectorAll("[data-model]")];
  const apps = rows.map((row) => JSON.parse(row.dataset.model));
  if (!list.childElementCount || !sameApps(installed, apps)) {
    closeMenu?.();
    rows.forEach((row, i) => wire(list, row, apps[i]));
    content.querySelector(".add button").onclick = () => dialogById("add").showModal();
    list.replaceChildren(content);
    installed = apps;
    document.dispatchEvent(new Event("skalet:apps"));
  } else {
    for (const [i, row] of rows.entries()) {
      const old = list.children[i];
      if (old.dataset.model === row.dataset.model) continue;
      old.dataset.model = row.dataset.model;
      old.querySelector(".tile-state")?.replaceWith(row.querySelector(".tile-state"));
      old.querySelector("template")?.replaceWith(row.querySelector("template"));
    }
    installed = apps;
  }
}
var LIVE_MS = 2e3;
function watchApps(list) {
  let timer;
  const look = () => void renderApps(list).catch(() => void 0);
  const follow = () => {
    clearInterval(timer);
    timer = void 0;
    if (document.visibilityState !== "visible") return;
    look();
    timer = setInterval(look, LIVE_MS);
  };
  document.addEventListener("visibilitychange", follow);
  if (document.visibilityState === "visible") timer = setInterval(look, LIVE_MS);
}
function addDialog(refresh) {
  const dialog = dialogById("add");
  const drop = dialog.querySelector(".drop");
  const file = dialog.querySelector("input[type=file]");
  if (!(drop instanceof HTMLElement) || !(file instanceof HTMLInputElement)) return;
  const upload = (chosen) => {
    if (!chosen) return;
    ownerFetch("/api/apps", { method: "POST", headers: { "content-type": "application/gzip" }, body: chosen }).then(async (response) => {
      if (!response.ok)
        throw new Error((await response.json()).error ?? "The install failed.");
      dialog.close();
      refresh();
    }).catch(showError).finally(() => {
      file.value = "";
    });
  };
  file.addEventListener("change", () => upload(file.files?.[0]));
  drop.addEventListener("dragover", (event) => {
    event.preventDefault();
    drop.classList.add("over");
  });
  drop.addEventListener("dragleave", () => drop.classList.remove("over"));
  drop.addEventListener("drop", (event) => {
    event.preventDefault();
    drop.classList.remove("over");
    upload(event.dataTransfer?.files[0]);
  });
}

// web/launcher/door.ts
function doorPanel(button2) {
  const dialog = dialogById("door");
  const status = dialog.querySelector("[role=status]");
  let entry = "", generation2 = 0, timer = 0;
  async function refresh() {
    const id = ++generation2;
    clearTimeout(timer);
    if (document.hidden) return;
    const value = (name) => dialog.querySelector('select[name="' + name + '"]')?.value ?? "";
    const preview = dialog.querySelector("[data-decision]:not(:disabled)")?.dataset;
    const seen = preview ? preview.id + "." + preview.digest : "";
    const q = dialog.open ? new URLSearchParams({ entry, seen, app: value("app"), direction: value("direction") }) : "badge=1";
    try {
      const { content, headers } = await fragment("/api/launcher/door?" + String(q));
      if (id !== generation2) return;
      const n = Number(headers.get("X-Skalet-Pending"));
      button2.textContent = n ? "Door (" + String(n) + ")" : "Door";
      for (const next of content.querySelectorAll("[data-slot]")) {
        const old = dialog.querySelector('[data-slot="' + next.dataset.slot + '"]');
        if (old && !old.isEqualNode(next)) {
          const focus = document.activeElement;
          const selector = focus instanceof HTMLButtonElement && focus.dataset.entry ? '[data-entry="' + CSS.escape(focus.dataset.entry) + '"]' : "select";
          const restore = old.contains(focus);
          old.replaceWith(next);
          if (restore)
            (next.querySelector(selector) ?? dialog.querySelector("button"))?.focus();
        }
      }
    } catch (err) {
      if (id === generation2 && dialog.open)
        status.textContent = err instanceof Error ? err.message : "Door unavailable.";
    } finally {
      if (id === generation2 && !document.hidden) timer = window.setTimeout(() => void refresh(), 3e3);
    }
  }
  dialog.addEventListener("click", (event) => {
    const target = event.target;
    if (!(target instanceof HTMLButtonElement)) return;
    const verdict = target.dataset.held;
    if (verdict) {
      generation2++;
      clearTimeout(timer);
      for (const control of dialog.querySelectorAll("[data-held]")) control.disabled = true;
      const settle = verdict === "arrived" || verdict === "lost";
      void api(settle ? "/api/held/settle" : "/api/held/decision", {
        id: target.dataset.id,
        ...settle ? { arrived: verdict === "arrived" } : { approve: verdict === "approve" }
      }).catch((err) => {
        status.textContent = err.message;
      }).finally(() => void refresh());
      return;
    }
    if (target.dataset.entry) {
      entry = target.dataset.entry;
      void refresh();
    }
    if (!target.dataset.decision) return;
    generation2++;
    clearTimeout(timer);
    dialog.querySelector('[data-entry="' + CSS.escape(target.dataset.id) + '"]')?.focus();
    for (const control of dialog.querySelectorAll("[data-decision]")) control.disabled = true;
    void api("/api/door/" + encodeURIComponent(target.dataset.id) + "/decision", {
      digest: target.dataset.digest,
      allow: target.dataset.decision === "allow"
    }).then(
      () => {
        if (entry === target.dataset.id) entry = "";
      },
      (err) => {
        status.textContent = err.message;
      }
    ).finally(() => void refresh());
  });
  button2.onclick = () => {
    dialog.showModal();
    status.textContent = "";
    void refresh();
  };
  dialog.onchange = () => {
    entry = "";
    void refresh();
  };
  dialog.onclose = () => {
    entry = "";
    dialog.querySelector('[data-slot="detail"]')?.replaceChildren();
    void refresh();
  };
  document.addEventListener("visibilitychange", () => void refresh());
  window.addEventListener("pagehide", () => {
    generation2++;
    clearTimeout(timer);
  });
  void refresh();
}

// web/launcher/app-frame.ts
var SIBLING_MS = 5e3;
function siblingListeners(app, opened) {
  return app.listeners.filter((l) => l.audience === "owner" && l.url !== null && l.name !== opened);
}
async function handoff(app, listener, origin) {
  const answer = await api(
    "/api/apps/" + encodeURIComponent(app.id) + "/browser/" + encodeURIComponent(listener.name),
    {}
  );
  const response = await fetch(origin + "/.skalet/listener?nonce=" + encodeURIComponent(answer.nonce), {
    credentials: "omit",
    redirect: "error",
    referrerPolicy: "no-referrer",
    signal: AbortSignal.timeout(5e3)
  });
  if (!response.ok || !answer.proof || (await response.json()).proof !== answer.proof)
    throw new Error("Listener unavailable");
  return answer;
}
function redeem(origin, ticket) {
  if (!ticket) return Promise.resolve();
  return new Promise((resolve) => {
    const holder = el("iframe", { hidden: "", title: "", sandbox: "allow-scripts allow-same-origin", referrerpolicy: "no-referrer" });
    const finish = () => {
      window.removeEventListener("message", heard);
      clearTimeout(timer);
      holder.remove();
      resolve();
    };
    const heard = (event) => {
      if (event.source === holder.contentWindow && event.origin === origin) finish();
    };
    const timer = setTimeout(finish, SIBLING_MS);
    window.addEventListener("message", heard);
    holder.src = origin + "/.skalet/open#" + new URLSearchParams({ ticket, tell: "1" }).toString();
    document.body.append(holder);
  });
}
async function authorizeSiblings(app, opened) {
  await Promise.all(
    siblingListeners(app, opened).map(async (listener) => {
      const origin = new URL(listener.url ?? "").origin;
      try {
        await redeem(origin, (await handoff(app, listener, origin)).ticket);
      } catch {
      }
    })
  );
}
function appFrame(origin, address) {
  const app = installedApps().find((a) => a.listeners.some((l) => l.url && new URL(l.url).origin === origin));
  const listener = app?.listeners.find((l) => l.url && new URL(l.url).origin === origin && l.audience === "owner");
  const name = "skalet-" + crypto.randomUUID();
  const frame = el("iframe", {
    name,
    title: app?.name ?? "App",
    class: "workspace-frame",
    // A page opens tabs of its own, a provider's sign-in for its connection among them: unsandboxed, as a sign-in page
    // needs to be. The browser lets it do so only in answer to the person's click.
    sandbox: "allow-scripts allow-forms allow-same-origin allow-downloads allow-modals allow-popups allow-popups-to-escape-sandbox",
    referrerpolicy: "no-referrer"
  });
  if (!app || !listener) return frame;
  const destination = new URL(address);
  if (destination.origin !== origin) return frame;
  void handoff(app, listener, origin).then(async ({ ticket }) => {
    if (!frame.isConnected) return;
    if (!ticket) {
      frame.src = destination.href;
      return;
    }
    await authorizeSiblings(app, listener.name);
    if (!frame.isConnected) return;
    frame.src = origin + "/.skalet/open#" + new URLSearchParams({ ticket, path: destination.pathname + destination.search + destination.hash }).toString();
  }).catch(() => {
    frame.title = "App unavailable";
    frame.srcdoc = "<p>This app could not open. Reopen it from the App menu. For a remote workspace, reconnect SSH first.</p>";
  });
  return frame;
}

// web/launcher/layout/setups.ts
var SINGLE = { id: "w1", name: "Single", kind: "single", tiles: { root: null, focus: null } };
var FIRST_SETUPS = { list: [SINGLE], current: "w1", start: "last", bar: "top" };
function currentSetup(setups) {
  return setups.list.find((setup) => setup.id === setups.current) ?? setups.list[0] ?? SINGLE;
}

// web/launcher/layout/tiles.ts
var GAP = 5;
var MIN_PANE = 120;
function panes(tile) {
  if (!tile) return [];
  return tile.kind === "pane" ? [tile] : [...panes(tile.first), ...panes(tile.second)];
}
function firstPart(room, ratio) {
  const wanted = Math.round(room * ratio);
  if (room >= 2 * MIN_PANE) return Math.min(room - MIN_PANE, Math.max(MIN_PANE, wanted));
  return Math.min(room, Math.max(0, wanted));
}
function arrange(root, room) {
  const placed = { panes: [], separators: [] };
  const walk = (tile, at2) => {
    if (tile.kind === "pane") {
      placed.panes.push({ id: tile.id, origin: tile.origin, rect: at2 });
      return;
    }
    const row = tile.dir === "row";
    const length = row ? at2.width : at2.height;
    const gap = Math.min(GAP, length);
    const first = firstPart(length - gap, tile.ratio);
    const second = length - gap - first;
    if (row) {
      walk(tile.first, { ...at2, width: first });
      placed.separators.push({ id: tile.id, dir: tile.dir, gap: { ...at2, x: at2.x + first, width: gap }, box: at2 });
      walk(tile.second, { ...at2, x: at2.x + first + gap, width: second });
    } else {
      walk(tile.first, { ...at2, height: first });
      placed.separators.push({ id: tile.id, dir: tile.dir, gap: { ...at2, y: at2.y + first, height: gap }, box: at2 });
      walk(tile.second, { ...at2, y: at2.y + first + gap, height: second });
    }
  };
  if (root) walk(root, room);
  return placed;
}
var overlap = (from, length, otherFrom, otherLength) => Math.min(from + length, otherFrom + otherLength) - Math.max(from, otherFrom);
function neighbour(placed, from, side) {
  const at2 = placed.panes.find((pane) => pane.id === from)?.rect;
  if (!at2) return placed.panes[0]?.id;
  let best;
  for (const { id, rect } of placed.panes) {
    if (id === from) continue;
    const across = side === "left" || side === "right" ? overlap(at2.y, at2.height, rect.y, rect.height) : overlap(at2.x, at2.width, rect.x, rect.width);
    const distances = {
      right: rect.x - (at2.x + at2.width),
      left: at2.x - (rect.x + rect.width),
      down: rect.y - (at2.y + at2.height),
      up: at2.y - (rect.y + rect.height)
    };
    const distance = distances[side];
    if (across <= 0 || distance < 0) continue;
    if (!best || distance < best.distance || distance === best.distance && across > best.across)
      best = { id, distance, across };
  }
  return best?.id;
}
function tabMenu(tiles, origin, multi = true) {
  const pane = panes(tiles.root).find((p) => p.origin === origin);
  const kept = pane?.place?.kind === "app" && pane.place.origin === origin;
  const items = [
    { label: "Split Right", action: { do: "split", side: "right", origin }, enabled: true },
    { label: "Split Down", action: { do: "split", side: "down", origin }, enabled: true }
  ];
  if (multi)
    items.push({
      label: "Keep Here",
      action: kept && pane ? { do: "unkeep", pane: pane.id } : { do: "keep", url: origin + "/", ...pane ? { pane: pane.id } : {} },
      enabled: !!pane,
      checked: kept
    });
  items.push({ label: "Close Pane", action: pane ? { do: "close", pane: pane.id } : { do: "close" }, enabled: !!pane });
  return items;
}

// web/launcher/browser-layout.ts
function browserLayout() {
  let layout = FIRST_SETUPS;
  const pages = /* @__PURE__ */ new Map();
  const frames = /* @__PURE__ */ new Map();
  let visible = false, lifted = false, booted = false;
  let top = 0, right = 0, bottom = 0;
  let callback;
  const compact = matchMedia("(max-width: 680px)");
  const pageNav = el("button", { type: "button", class: "page", "aria-label": "Next pane" });
  pageNav.hidden = true;
  document.querySelector(".actions")?.prepend(pageNav);
  const valid = (value) => {
    if (typeof value !== "string") return void 0;
    const u = URL.parse(value);
    if (!u || u.username || u.password || !installedApps().some(
      (a) => a.listeners.some((l) => l.audience === "owner" && l.url && new URL(l.url).origin === u.origin)
    ))
      return void 0;
    return u.origin;
  };
  function remember(address) {
    const origin = valid(address);
    if (!origin) return void 0;
    if (!pages.has(origin))
      pages.set(origin, {
        origin,
        url: address,
        title: installedApps().find((a) => a.open && new URL(a.open).origin === origin)?.name ?? origin
      });
    return origin;
  }
  const room = () => ({
    x: 0,
    y: top,
    width: Math.max(0, innerWidth - right),
    height: Math.max(0, innerHeight - top - bottom)
  });
  function draw() {
    const here = currentSetup(layout);
    const box = room();
    let placed = arrange(here.tiles.root, box);
    const activity = placed.panes[1]?.id;
    const i = Math.max(
      0,
      placed.panes.findIndex((p) => p.id === here.tiles.focus)
    );
    pageNav.hidden = !compact.matches || !visible || placed.panes.length < 2;
    if (!pageNav.hidden) {
      pageNav.textContent = "Pane " + String(i + 1) + " / " + placed.panes.length;
      const pane = placed.panes[i];
      if (pane) placed = { panes: [{ ...pane, rect: box }], separators: [] };
    }
    const pinned = new Map(panes(here.tiles.root).map((p) => [p.id, p.place ?? null]));
    const seen = /* @__PURE__ */ new Set();
    for (const p of placed.panes) {
      const page = p.origin && pages.get(p.origin);
      if (!page || !visible || lifted) continue;
      let f = frames.get(page.origin);
      if (!f) {
        f = appFrame(page.origin, page.url);
        frames.set(page.origin, f);
        document.body.append(f);
      }
      seen.add(page.origin);
      f.dataset.pane = p.id;
      f.hidden = false;
      const rect = p.rect;
      Object.assign(f.style, {
        left: rect.x + "px",
        top: rect.y + "px",
        width: rect.width + "px",
        height: rect.height + "px"
      });
    }
    for (const [origin, f] of frames) {
      if (!pages.has(origin)) {
        f.remove();
        frames.delete(origin);
      } else f.hidden = !seen.has(origin);
    }
    const shown = visible ? placed.panes.find((p) => p.id === here.tiles.focus)?.origin ?? null : null;
    callback?.({
      open: [...pages.values()],
      shown,
      setups: layout,
      tiles: {
        visible,
        lifted,
        focus: here.tiles.focus,
        room: box,
        panes: placed.panes.map((p) => ({ ...p, activity: p.id === activity, place: pinned.get(p.id) ?? null })),
        separators: placed.separators
      }
    });
  }
  function edit(action2) {
    editWorkspace(action2, (state) => {
      pages.clear();
      for (const url of state.pages) remember(url);
      layout = state.layout;
      visible = state.visible;
      draw();
    });
  }
  function show(url) {
    if (url !== null && !valid(url)) return;
    const action2 = url === null ? { scope: "page", do: "home" } : { scope: "page", do: "open", url };
    edit(action2);
  }
  function setups(action2) {
    edit({ scope: "setup", ...action2 });
  }
  function tiles(action2) {
    const here = currentSetup(layout), t = here.tiles;
    if (action2.do === "lift") {
      lifted = action2.on;
      draw();
      return;
    }
    lifted = false;
    switch (action2.do) {
      case "menu": {
        const dialog = el("dialog", { "aria-label": "Pane menu" });
        for (const item of tabMenu(t, action2.origin, here.kind === "multi")) {
          const btn = el("button", { type: "button" }, item.label);
          btn.disabled = !item.enabled;
          btn.addEventListener("click", () => {
            dialog.close();
            tiles(item.action);
          });
          dialog.append(btn);
        }
        const dismiss = el("button", { type: "button" }, "Close menu");
        dismiss.onclick = () => dialog.close();
        dialog.append(dismiss);
        dialog.onclose = () => dialog.remove();
        document.body.append(dialog);
        dialog.showModal();
        return;
      }
      case "move": {
        const pane = neighbour(arrange(t.root, room()), t.focus, action2.side);
        if (pane) tiles({ do: "focus", pane });
        return;
      }
      default:
        edit({ scope: "tile", ...action2 });
    }
  }
  pageNav.onclick = () => {
    const t = currentSetup(layout).tiles, ps = panes(t.root);
    const p = ps[(ps.findIndex((p2) => p2.id === t.focus) + 1) % ps.length];
    if (p) tiles({ do: "focus", pane: p.id });
  };
  document.addEventListener("skalet:apps", () => {
    edit({ scope: "workspace", do: booted ? "sync" : "boot" });
    booted = true;
  });
  document.addEventListener("click", (e) => {
    const a = e.target instanceof Element ? e.target.closest("a[href]") : null;
    if (a instanceof HTMLAnchorElement && valid(a.href)) {
      e.preventDefault();
      show(a.href);
    }
  });
  document.addEventListener("skalet:open-app", (e) => {
    if (e instanceof CustomEvent && typeof e.detail === "string") show(e.detail);
  });
  document.addEventListener("keydown", (e) => {
    if (!(e.metaKey || e.ctrlKey)) return;
    if (e.shiftKey && e.code === "KeyH") {
      e.preventDefault();
      show(null);
    } else if (e.shiftKey && ["BracketLeft", "BracketRight"].includes(e.code)) {
      e.preventDefault();
      setups({ do: "step", by: e.code === "BracketLeft" ? -1 : 1 });
    } else if (!e.shiftKey && /^[1-9]$/.test(e.key)) {
      const target = layout.list[Number(e.key) - 1];
      if (target) {
        e.preventDefault();
        setups({ do: "show", setup: target.id });
      }
    }
  });
  let swipe = 0, previous = 0;
  document.addEventListener(
    "wheel",
    (event) => {
      if (!visible || event.ctrlKey || Math.abs(event.deltaX) <= Math.abs(event.deltaY) * 2) return;
      if (event.timeStamp - previous > 250) swipe = 0;
      previous = event.timeStamp;
      swipe += event.deltaX;
      if (Math.abs(swipe) > 100) {
        setups({ do: "step", by: swipe > 0 ? 1 : -1 });
        swipe = 0;
        previous = event.timeStamp + 450;
      }
    },
    { passive: true }
  );
  window.addEventListener("blur", () => {
    requestAnimationFrame(() => {
      const f = document.activeElement;
      if (f instanceof HTMLIFrameElement && f.dataset.pane && f.dataset.pane !== currentSetup(layout).tiles.focus)
        tiles({ do: "focus", pane: f.dataset.pane });
    });
  });
  window.addEventListener("resize", draw);
  compact.addEventListener("change", draw);
  return {
    show,
    tiles,
    setups,
    onPages(fn) {
      callback = fn;
      draw();
    },
    close(origin) {
      const action2 = { scope: "page", do: "close", origin };
      edit(action2);
    },
    inset(t, r, b = 0) {
      if (t === top && r === right && b === bottom) return;
      top = t;
      right = r;
      bottom = b;
      draw();
    }
  };
}

// web/launcher/pages.ts
var NONE = { open: [], shown: null };
function appOf(origin, apps) {
  return apps.find(
    (app) => app.listeners.some((listener) => listener.url !== null && URL.parse(listener.url)?.origin === origin)
  );
}
function pageName(page, app) {
  return app?.name ?? (page.title || page.origin);
}

// web/launcher/setups.ts
var MOST = 9;
var NO_SETUPS = { list: [], current: "", start: "last", bar: "top" };
function moveBy(setups, id, by) {
  const at2 = setups.list.findIndex((setup) => setup.id === id);
  const to = at2 + by;
  return at2 >= 0 && to >= 0 && to < setups.list.length ? { do: "move", setup: id, to } : void 0;
}
var canAdd = (setups) => setups.list.length < MOST;

// web/launcher/setups-bar.ts
var KIND_NAMES = { single: "One app at a time", multi: "Apps side by side" };
var KEY2 = /Mac/.test(navigator.userAgent) ? "\u2318" : "Ctrl+";
function setupsBar(ask) {
  const dots = el("div", { class: "setup-dots" });
  const name = el("button", { id: "setups-edit", class: "setup-name", type: "button", title: "Edit setups" });
  const element = el("div", { class: "setups", role: "group", "aria-label": "Setups" }, dots, name);
  element.hidden = true;
  const rows = el("ol", { class: "setup-rows" });
  const addSingle = el("button", { type: "button" }, "Add one app at a time");
  const addMulti = el("button", { type: "button" }, "Add apps side by side");
  const close = el("button", { class: "round", "aria-label": "Close" }, "\u2715");
  const dialog = el(
    "dialog",
    { id: "setups", "aria-labelledby": "setups-title" },
    el("form", { method: "dialog", class: "dialog-head" }, el("h2", { id: "setups-title" }, "Setups"), close),
    el(
      "div",
      { class: "dialog-body" },
      el("p", { class: "muted" }, `Swipe between them, or press ${KEY2}1 to 9. Each keeps its own arrangement.`),
      rows,
      el("div", { class: "row" }, addSingle, addMulti)
    )
  );
  const position = el(
    "select",
    { "aria-label": "Open app bar" },
    el("option", { value: "top" }, "Top bar"),
    el("option", { value: "bottom" }, "Bottom dock")
  );
  const startup = el("select", { "aria-label": "Setup at startup" });
  position.onchange = () => ask({ do: "bar", at: position.value === "bottom" ? "bottom" : "top" });
  startup.onchange = () => ask({ do: "start", start: startup.value });
  dialog.append(el("label", {}, "Open apps ", position), el("label", {}, "At startup ", startup));
  document.body.append(dialog);
  addSingle.addEventListener("click", () => ask({ do: "add", kind: "single" }));
  addMulti.addEventListener("click", () => ask({ do: "add", kind: "multi" }));
  name.addEventListener("click", () => {
    if (!dialog.open) dialog.showModal();
  });
  let current = NO_SETUPS;
  function row(setup, index) {
    const input = el("input", {
      type: "text",
      value: setup.name,
      maxlength: "32",
      "aria-label": "Name of setup " + String(index + 1)
    });
    input.addEventListener("change", () => {
      const text = input.value.trim();
      if (text && text !== setup.name) ask({ do: "rename", setup: setup.id, name: text });
      else input.value = setup.name;
    });
    const button2 = (label, action2, title2) => {
      const node = el("button", { type: "button", class: "round", "aria-label": title2, title: title2 }, label);
      node.disabled = action2 === void 0;
      if (action2) node.addEventListener("click", () => ask(action2));
      return node;
    };
    return el(
      "li",
      { class: setup.id === current.current ? "setup-row shown" : "setup-row" },
      el("span", { class: "setup-number" }, KEY2 + String(index + 1)),
      el("span", { class: "setup-field" }, input, el("small", { class: "muted" }, KIND_NAMES[setup.kind])),
      button2("\u2191", moveBy(current, setup.id, -1), "Move up"),
      button2("\u2193", moveBy(current, setup.id, 1), "Move down"),
      button2("\u2212", current.list.length > 1 ? { do: "remove", setup: setup.id } : void 0, "Remove " + setup.name)
    );
  }
  function draw(setups) {
    current = setups;
    element.hidden = setups.list.length === 0;
    dots.replaceChildren(
      ...setups.list.map((setup, index) => {
        const shown = setup.id === setups.current;
        const dot = el("button", {
          type: "button",
          class: "setup-dot",
          "aria-label": `${setup.name} (${KEY2}${String(index + 1)})`,
          title: setup.name,
          "aria-pressed": shown ? "true" : "false"
        });
        dot.addEventListener("click", () => ask({ do: "show", setup: setup.id }));
        return dot;
      })
    );
    position.value = setups.bar;
    startup.replaceChildren(
      el("option", { value: "last" }, "Last setup"),
      ...setups.list.map((s) => el("option", { value: s.id }, s.name))
    );
    startup.value = setups.start;
    name.textContent = setups.list.find((setup) => setup.id === setups.current)?.name ?? "";
    if (!rows.contains(document.activeElement)) rows.replaceChildren(...setups.list.map(row));
    addSingle.disabled = !canAdd(setups);
    addMulti.disabled = !canAdd(setups);
  }
  return { element, draw };
}

// web/launcher/view-frames.ts
function viewFrames(view) {
  const grid = el("div", { class: "view-grid", "data-panes": String(view.panes.length) });
  view.panes.forEach((pane) => {
    const frame = el("iframe", { sandbox: "allow-scripts", referrerpolicy: "no-referrer", title: pane.title });
    frame.addEventListener("load", () => frame.contentWindow?.postMessage(pane.html, "*"), { once: true });
    frame.src = "/.skalet/view-host";
    grid.append(el("section", {}, view.panes.length > 1 ? el("h3", {}, pane.title) : null, frame));
  });
  return {
    grid,
    close() {
      grid.remove();
    },
    show(on) {
      grid.hidden = !on;
    }
  };
}

// web/launcher/pane-menu.ts
var button = (label, act2) => {
  const node = el("button", { type: "button" }, label);
  node.addEventListener("click", act2);
  return node;
};
function paneMenu(open, shown, place, pin) {
  const apps = installedApps();
  const items = [];
  for (const page of open) {
    if (!shown.has(page.origin))
      items.push(button(pageName(page, appOf(page.origin, apps)), () => place(page.origin + "/")));
  }
  for (const app of apps) {
    const url = app.open;
    if (!url || open.some((page) => page.origin === URL.parse(url)?.origin)) continue;
    const launch = button(app.name, () => place(url));
    launch.prepend(icon(app));
    items.push(launch);
  }
  for (const entry of keptMenuEntries()) {
    const id = entry.dataset.view;
    if (id) items.push(button("Keep " + (entry.textContent ?? "view") + " here", () => pin(id)));
  }
  return el(
    "section",
    { class: "pane-home", "aria-label": "Pane app menu" },
    el("h2", {}, "Apps"),
    el(
      "div",
      { class: "pane-actions" },
      ...items,
      button("Add an app", () => dialogById("add").showModal())
    ),
    button("App menu", () => byId("app-menu").click())
  );
}
function activityPane() {
  const list = el("ul", { class: "pane-activity" });
  const root = el(
    "section",
    { class: "pane-home", "aria-label": "Recent activity" },
    el("h2", {}, "Recent activity"),
    list,
    button("Open sidebar", () => {
      if (byId("sidebar").hidden) byId("sidebar-button").click();
    })
  );
  let refresh;
  let loaded = false;
  function load() {
    if (refresh) return;
    refresh = api("/api/sessions").then(({ sessions }) => {
      const rows = sessions.flatMap((s) => s.entries).toSorted((a, b) => b.at.localeCompare(a.at)).slice(0, 3);
      list.replaceChildren(...rows.map((row) => el("li", {}, row.text)));
      loaded = true;
    }).catch(() => {
      list.replaceChildren();
    }).finally(() => {
      refresh = void 0;
    });
  }
  document.addEventListener("skalet:apps", () => {
    if (root.isConnected) load();
  });
  return () => {
    if (!loaded) load();
    return root;
  };
}

// web/launcher/tiles.ts
var EDGE = 0.25;
var EDGE_RATIO = 0.01;
var NOWHERE = { x: 0, y: 0, width: 0, height: 0 };
var NO_TILES = {
  visible: false,
  lifted: false,
  focus: null,
  room: NOWHERE,
  panes: [],
  separators: []
};
function zoneAt(rect, x, y) {
  const across = rect.width > 0 ? (x - rect.x) / rect.width : 0.5;
  const down = rect.height > 0 ? (y - rect.y) / rect.height : 0.5;
  const nearest = [
    ["left", across],
    ["right", 1 - across],
    ["up", down],
    ["down", 1 - down]
  ];
  const [side, distance] = nearest.reduce((best, each) => each[1] < best[1] ? each : best);
  return distance < EDGE ? side : "middle";
}
function zoneBox(rect, zone) {
  const halfWidth = Math.round(rect.width / 2);
  const halfHeight = Math.round(rect.height / 2);
  switch (zone) {
    case "left":
      return { ...rect, width: halfWidth };
    case "right":
      return { ...rect, x: rect.x + rect.width - halfWidth, width: halfWidth };
    case "up":
      return { ...rect, height: halfHeight };
    case "down":
      return { ...rect, y: rect.y + rect.height - halfHeight, height: halfHeight };
    case "middle":
      return rect;
  }
}
function dropAction(pane, zone, origin) {
  if (!pane) return { do: "split", side: "right", origin };
  if (zone === "middle") return { do: "place", pane: pane.id, url: origin + "/" };
  return { do: "split", side: zone, origin, pane: pane.id };
}
function dropAppAction(pane, zone, url) {
  if (!pane) return { do: "keep", url };
  if (zone === "middle") return { do: "keep", url, pane: pane.id };
  return { do: "keep", url, pane: pane.id, side: zone };
}
function ratioAt(separator, x, y) {
  const { box, gap } = separator;
  const row = separator.dir === "row";
  const room = row ? box.width - gap.width : box.height - gap.height;
  const at2 = row ? x - box.x - gap.width / 2 : y - box.y - gap.height / 2;
  const ratio = room > 0 ? at2 / room : 0.5;
  return Math.min(1 - EDGE_RATIO, Math.max(EDGE_RATIO, ratio));
}
function focusedPane(tiles) {
  if (tiles.panes.length < 2) return void 0;
  return tiles.panes.find((pane) => pane.id === tiles.focus);
}

// web/launcher/stage.ts
var DRAGGED = "application/x-skalet-page";
var DRAGGED_APP = "application/x-skalet-app";
function at(node, box, room, grow = 0) {
  node.style.left = `${box.x - room.x - grow}px`;
  node.style.top = `${box.y - room.y - grow}px`;
  node.style.width = `${box.width + 2 * grow}px`;
  node.style.height = `${box.height + 2 * grow}px`;
}
function stage(ask) {
  const under = el("div", { class: "stage-layer" });
  const above = el("div", { class: "stage-layer" });
  const lining = el("div", { class: "stage-layer" });
  const root = el("div", { id: "stage", class: "stage" }, under, lining, above);
  root.hidden = true;
  document.body.append(root);
  const lines = /* @__PURE__ */ new Map();
  const views2 = /* @__PURE__ */ new Map();
  let current;
  let dragged = null;
  let draggedApp = null;
  function line(id) {
    const known = lines.get(id);
    if (known) return known;
    const node = el("div", { class: "split-line", role: "separator", title: "Drag to resize. Double-click to even." });
    node.addEventListener("pointerdown", (event) => {
      if (event.button !== 0) return;
      event.preventDefault();
      node.setPointerCapture(event.pointerId);
      node.classList.add("dragging");
    });
    node.addEventListener("pointermove", (event) => {
      const sep = views2.get(id);
      if (!sep || !node.hasPointerCapture(event.pointerId)) return;
      const ratio = ratioAt(sep, event.clientX, event.clientY);
      const row = sep.dir === "row";
      const offset = row ? sep.box.x + ratio * (sep.box.width - sep.gap.width) - sep.gap.x : sep.box.y + ratio * (sep.box.height - sep.gap.height) - sep.gap.y;
      node.style.translate = row ? offset + "px 0" : "0 " + offset + "px";
    });
    node.addEventListener("pointerup", (event) => {
      const sep = views2.get(id);
      if (!node.hasPointerCapture(event.pointerId)) return;
      node.releasePointerCapture(event.pointerId);
      if (sep) ask({ do: "resize", split: id, ratio: ratioAt(sep, event.clientX, event.clientY) });
    });
    node.addEventListener("lostpointercapture", () => {
      node.style.translate = "";
      node.classList.remove("dragging");
    });
    node.addEventListener("dblclick", () => ask({ do: "even", split: id }));
    lines.set(id, node);
    return node;
  }
  const activity = activityPane();
  const showing = /* @__PURE__ */ new Map();
  function home(pane, tiles, open, recent) {
    const shown = new Set(tiles.panes.flatMap((each) => each.origin ? [each.origin] : []));
    const content = recent ? activity() : paneMenu(
      open,
      shown,
      (url) => ask({ do: "place", pane: pane.id, url }),
      (view) => ask({ do: "keep-view", pane: pane.id, view })
    );
    return el("div", { class: "split-home", "data-pane": pane.id }, content);
  }
  function kept(pane, place) {
    const node = el("div", { class: "split-place", "data-pane": pane.id });
    node.addEventListener("pointerdown", (event) => {
      if (event.target === node) ask({ do: "focus", pane: pane.id });
    });
    if (place.kind === "view") {
      const saved = keptMenuEntries().find((entry) => entry.dataset.view === place.view);
      if (saved) {
        const active = showing.get(pane.id);
        if (active?.id === place.view) return active.node;
        const open2 = el("button", { type: "button", class: "split-place-app" }, saved.textContent);
        open2.addEventListener("click", () => {
          const view = keptViews().get(place.view);
          if (!view) return;
          const content = viewFrames(view);
          const close = el("button", { type: "button" }, "Close view");
          close.addEventListener("click", () => {
            content.close();
            showing.delete(pane.id);
            document.dispatchEvent(new Event("skalet:kept-views"));
          });
          const expand = el("button", { type: "button" }, "Expand");
          expand.addEventListener("click", () => saved.click());
          node.className = "split-view";
          node.setAttribute("role", "region");
          node.setAttribute("aria-label", view.title);
          node.replaceChildren(el("header", {}, el("h2", {}, view.title), expand, close), content.grid);
          showing.set(pane.id, { id: place.view, node, content });
          content.show(true);
        });
        node.append(open2);
      } else node.append(el("span", { class: "muted" }, "Saved view unavailable"));
      const forget = el("button", { type: "button" }, "Forget this place");
      forget.addEventListener("click", () => ask({ do: "unkeep", pane: pane.id }));
      node.append(forget);
      return node;
    }
    const app = appOf(place.origin, installedApps());
    if (!app) {
      const forget = el("button", { type: "button" }, "Forget this place");
      forget.addEventListener("click", () => ask({ do: "unkeep", pane: pane.id }));
      node.append(el("span", { class: "muted" }, place.origin), forget);
      return node;
    }
    const open = el(
      "button",
      { type: "button", class: "split-place-app", title: "Open " + app.name },
      icon(app),
      el("span", {}, app.name)
    );
    open.addEventListener("click", () => ask({ do: "place", pane: pane.id, url: app.open ?? place.origin + "/" }));
    node.append(open);
    return node;
  }
  function dropZone(pane, box, room, name) {
    const node = el("div", { class: "split-drop", ...pane ? { "data-pane": pane.id } : {} }, el("span", {}, name));
    const mark = el("div", { class: "split-zone" });
    mark.hidden = true;
    node.append(mark);
    at(node, box, room);
    let zone = "middle";
    node.addEventListener("dragover", (event) => {
      const types = event.dataTransfer?.types ?? [];
      if (!types.includes(DRAGGED) && !types.includes(DRAGGED_APP)) return;
      event.preventDefault();
      if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
      zone = pane ? zoneAt(box, event.clientX, event.clientY) : "middle";
      mark.hidden = false;
      at(mark, zoneBox(box, zone), box);
    });
    node.addEventListener("dragleave", () => {
      mark.hidden = true;
    });
    node.addEventListener("drop", (event) => {
      const url = event.dataTransfer?.getData(DRAGGED_APP) || draggedApp;
      const origin = event.dataTransfer?.getData(DRAGGED) || dragged;
      if (!url && !origin) return;
      event.preventDefault();
      dragged = null;
      draggedApp = null;
      ask(url ? dropAppAction(pane, zone, url) : dropAction(pane, zone, origin ?? ""));
    });
    return node;
  }
  function draw(tiles, open) {
    current = tiles;
    root.hidden = !tiles.visible;
    if (!tiles.visible) {
      for (const view of showing.values()) view.content.show(false);
      return;
    }
    const room = tiles.room;
    at(root, room, { x: 0, y: 0, width: 0, height: 0 });
    const names = new Map(open.map((page) => [page.origin, pageName(page, appOf(page.origin, installedApps()))]));
    const children = [];
    const drops = [];
    const focus = focusedPane(tiles);
    if (focus) {
      const edge = el("div", { class: "split-focus" });
      at(edge, focus.rect, room, 1);
      children.push(edge);
    }
    for (const pane of tiles.panes)
      if (pane.origin === null) {
        const node = pane.place ? kept(pane, pane.place) : home(pane, tiles, open, pane.activity === true);
        at(node, pane.rect, room);
        children.push(node);
      }
    views2.clear();
    for (const separator of tiles.separators) {
      views2.set(separator.id, separator);
      const node = line(separator.id);
      node.dataset.dir = separator.dir;
      node.setAttribute("aria-orientation", separator.dir === "row" ? "vertical" : "horizontal");
      at(node, separator.gap, room);
      if (!node.isConnected) lining.append(node);
    }
    for (const [id, node] of lines)
      if (!views2.has(id)) {
        node.remove();
        lines.delete(id);
      }
    if (tiles.lifted) {
      if (tiles.panes.length === 0) drops.push(dropZone(void 0, room, room, "Drop here to show it"));
      for (const pane of tiles.panes)
        drops.push(dropZone(pane, pane.rect, room, pane.origin && names.get(pane.origin) || "App menu"));
    }
    const wanted = new Set(children);
    for (const [pane, view] of showing) {
      if (wanted.has(view.node)) view.content.show(!tiles.lifted);
      else {
        view.content.close();
        showing.delete(pane);
      }
    }
    for (const child of under.querySelectorAll(":scope > *")) if (!wanted.has(child)) child.remove();
    for (const child of children) if (child.parentElement !== under) under.append(child);
    above.replaceChildren(...drops);
  }
  const lift = (on) => {
    if (on) ask({ do: "lift", on: true });
    else if (current?.lifted) ask({ do: "lift", on: false });
  };
  return {
    draw,
    dragging: (origin) => {
      dragged = origin;
      lift(origin !== null);
    },
    draggingApp: (url) => {
      draggedApp = url;
      lift(url !== null);
    }
  };
}

// web/launcher/workspace-pages.ts
function workspacePages() {
  const workspace = browserLayout();
  const home = byId("app-menu");
  home.hidden = false;
  home.addEventListener("click", () => {
    for (const dialog of document.querySelectorAll("dialog[open]")) dialog.close();
    workspace.show(null);
  });
  document.body.classList.add("workspace");
  const nav = byId("pages");
  const bar = byId("top");
  const side = byId("sidebar");
  const dock = el("div", { id: "dock", class: "dock" });
  dock.hidden = true;
  document.body.append(dock);
  let current = NONE;
  let tiles = NO_TILES;
  let setups = NO_SETUPS;
  const ask = (action2) => workspace.tiles(action2);
  const panes2 = stage(ask);
  const dots = setupsBar((action2) => workspace.setups(action2));
  if (dots) bar.insertBefore(dots.element, bar.querySelector(".actions"));
  const room = () => {
    const bottom = dock.hidden ? 0 : dock.offsetHeight;
    document.body.style.setProperty("--dock", `${String(bottom)}px`);
    workspace.inset(bar.getBoundingClientRect().bottom, side.hidden ? 0 : side.offsetWidth, bottom);
  };
  const placeBar = () => {
    const bottom = setups.bar === "bottom";
    document.body.classList.toggle("bar-bottom", bottom);
    if (bottom && nav.parentElement !== dock) dock.append(nav);
    if (!bottom && nav.parentElement !== bar) bar.insertBefore(nav, dots?.element ?? bar.querySelector(".actions"));
    dock.hidden = !bottom || nav.hidden;
  };
  const menu = (origin, x, y) => ask({ do: "menu", origin, x: Math.max(0, Math.round(x)), y: Math.max(0, Math.round(y)) });
  const draw = () => {
    const { open, shown } = current;
    nav.hidden = open.length === 0;
    document.body.classList.toggle("showing", shown !== null || tiles.visible);
    const at2 = (here) => here ? { "aria-current": "page" } : {};
    const apps = panes2 ? !tiles.visible : shown === null;
    if (apps) home.setAttribute("aria-current", "page");
    else home.removeAttribute("aria-current");
    const items = open.map((page) => {
      const app = appOf(page.origin, installedApps());
      const name = pageName(page, app);
      const inPane = tiles.visible && tiles.panes.some((pane) => pane.origin === page.origin);
      const button2 = el(
        "button",
        {
          class: inPane ? "page in-pane" : "page",
          type: "button",
          title: name,
          ...at2(page.origin === shown),
          ...panes2 ? { draggable: "true" } : {}
        },
        app ? icon(app) : null,
        el("span", {}, name)
      );
      button2.addEventListener("click", () => workspace.show(page.origin));
      const close = el("button", { class: "page-close", type: "button", "aria-label": "Close " + name }, "\xD7");
      close.addEventListener("click", () => workspace.close(page.origin));
      if (!panes2) return el("span", { class: "page-item" }, button2, close);
      button2.addEventListener("contextmenu", (event) => {
        event.preventDefault();
        menu(page.origin, event.clientX, event.clientY);
      });
      button2.addEventListener("dragstart", (event) => {
        event.dataTransfer?.setData(DRAGGED, page.origin);
        if (event.dataTransfer) event.dataTransfer.effectAllowed = "move";
        panes2.dragging(page.origin);
      });
      button2.addEventListener("dragend", () => panes2.dragging(null));
      const more = el(
        "button",
        { class: "page-more", type: "button", "aria-label": "More for " + name, "aria-haspopup": "menu" },
        "\u22EF"
      );
      more.addEventListener("click", () => {
        const box = more.getBoundingClientRect();
        menu(page.origin, box.left, box.bottom);
      });
      return el("span", { class: "page-item" }, button2, more, close);
    });
    nav.replaceChildren(...items);
    placeBar();
    dots?.draw(setups);
    panes2?.draw(tiles, open);
    room();
  };
  workspace.onPages((value) => {
    current = value;
    tiles = value.tiles;
    setups = value.setups;
    draw();
  });
  if (panes2) {
    document.addEventListener("dragstart", (event) => {
      const tile = event.target instanceof Element ? event.target.closest("#apps .tile a.tile-open") : null;
      const url = tile instanceof HTMLAnchorElement ? tile.href : "";
      if (!url || !event.dataTransfer) return;
      event.dataTransfer.setData(DRAGGED_APP, url);
      event.dataTransfer.effectAllowed = "copyMove";
      panes2.draggingApp(url);
    });
    document.addEventListener("dragend", () => panes2.draggingApp(null));
  }
  document.addEventListener("skalet:apps", draw);
  document.addEventListener("skalet:kept-views", draw);
  new ResizeObserver(room).observe(bar);
  new ResizeObserver(room).observe(side);
  new ResizeObserver(room).observe(dock);
  new MutationObserver(room).observe(side, { attributes: true, attributeFilter: ["hidden"] });
  room();
}

// web/launcher/connectors.ts
var DESCRIPTION_MAX = 256 * 1024;
function readDescription(text) {
  if (text.length > DESCRIPTION_MAX) throw new Error("The description is larger than 256 KiB.");
  try {
    return JSON.parse(text);
  } catch {
    throw new Error("The description is not JSON.");
  }
}
function inputValues(form) {
  const values = {};
  for (const input of form.querySelectorAll("input[name]")) {
    const secret = input.hasAttribute("data-secret");
    if (secret && !input.value) continue;
    values[input.name] = secret ? input.value : input.value.trim();
    if (secret) input.value = "";
  }
  return values;
}
function clientValues(form) {
  const field2 = (name) => form.elements.namedItem(name);
  const values = {
    clientId: field2("clientId").value.trim(),
    redirectHost: field2("redirectHost").value
  };
  const secret = field2("clientSecret");
  if (secret.value) values.clientSecret = secret.value;
  secret.value = "";
  return values;
}
function showKind(form, kind) {
  for (const label of form.querySelectorAll("[data-kind]")) {
    const on = label.dataset.kind === "api" === (kind === "api");
    label.hidden = !on;
    for (const control of label.querySelectorAll("input, textarea"))
      control.disabled = !on;
  }
}
function connectors(panel) {
  const list = panel.querySelector("[data-connectors]");
  const status = panel.querySelector("[data-connector-status]");
  const form = panel.querySelector("[data-discover]");
  const kind = form.elements.namedItem("kind");
  const refresh = async () => list.replaceChildren((await fragment("/api/connectors")).content);
  const run = async (button2, action2) => {
    button2.disabled = true;
    try {
      await action2();
      await refresh();
    } catch (err) {
      status.textContent = err instanceof Error ? err.message : "Connector unavailable.";
    } finally {
      button2.disabled = false;
    }
  };
  const path = (row) => "/api/connectors/" + encodeURIComponent(row.dataset.id);
  list.onclick = (event) => {
    const button2 = event.target;
    if (!(button2 instanceof HTMLButtonElement)) return;
    const row = button2.closest("[data-revision]");
    if (!row) return;
    if (button2.hasAttribute("data-sign-in")) {
      void run(button2, async () => {
        const { url } = await api(path(row) + "/sign-in", { revision: row.dataset.revision });
        if (!["https:", "http:"].includes(new URL(url).protocol)) throw new Error("Skalet sent no page to sign in on.");
        status.replaceChildren(
          "Sign in on ",
          el("a", { href: url, target: "_blank", rel: "noopener noreferrer" }, "its page"),
          ", then come back here."
        );
        window.addEventListener("focus", () => void refresh().catch(() => void 0), { once: true });
      });
      return;
    }
    if (button2.dataset.action)
      void run(button2, () => api(path(row), { action: button2.dataset.action, revision: row.dataset.revision }));
  };
  list.onchange = (event) => {
    const select = event.target;
    if (!(select instanceof HTMLSelectElement) || !select.dataset.tool) return;
    const row = select.closest("[data-revision]");
    if (!row) return;
    select.disabled = true;
    void api(path(row) + "/rules", {
      revision: row.dataset.revision,
      tool: select.dataset.tool,
      rule: select.value
    }).then(refresh).catch((err) => {
      status.textContent = err instanceof Error ? err.message : "The rule was not saved.";
      select.disabled = false;
    });
  };
  list.onsubmit = (event) => {
    const inputs = event.target;
    if (!(inputs instanceof HTMLFormElement)) return;
    const client = inputs.hasAttribute("data-client");
    if (!client && !inputs.hasAttribute("data-inputs")) return;
    event.preventDefault();
    const row = inputs.closest("[data-revision]");
    const body = client ? { revision: row.dataset.revision, ...clientValues(inputs) } : { revision: row.dataset.revision, values: inputValues(inputs) };
    status.textContent = "Saving\u2026";
    void run(inputs.querySelector("button"), async () => {
      await api(path(row) + (client ? "/client" : "/inputs"), body);
      status.textContent = "Saved.";
    });
  };
  kind.onchange = () => showKind(form, kind.value);
  showKind(form, kind.value);
  form.onsubmit = (event) => {
    event.preventDefault();
    const data = new FormData(form);
    const button2 = form.querySelector("button");
    if (kind.value === "api") {
      const file = form.elements.namedItem("file").files?.[0];
      status.textContent = "Reading the description\u2026";
      void run(button2, async () => {
        if (file && file.size > DESCRIPTION_MAX) throw new Error("The description is larger than 256 KiB.");
        const description = readDescription(file ? await file.text() : String(data.get("api") ?? ""));
        await api("/api/connectors", { id: data.get("id"), kind: "api", api: description });
        status.textContent = "Fill in its inputs, review its tools and turn on the connection.";
        form.reset();
        showKind(form, kind.value);
      });
      return;
    }
    const secret = form.elements.namedItem("bearer");
    secret.value = "";
    if (!data.get("bearer")) data.delete("bearer");
    status.textContent = "Discovering tools\u2026";
    void run(button2, async () => {
      await api("/api/connectors", Object.fromEntries(data));
      status.textContent = "Review the tools and turn on the connector.";
      form.reset();
    });
  };
}

// web/launcher/install.ts
var available;
var installed2 = false;
var redraw;
window.addEventListener("beforeinstallprompt", (event) => {
  event.preventDefault();
  available = event;
  redraw?.();
});
window.addEventListener("appinstalled", () => {
  installed2 = true;
  available = void 0;
  redraw?.();
});
function installWorkspace(section) {
  section.querySelector("a").textContent = location.origin + "/";
  const button2 = section.querySelector("button");
  redraw = () => {
    const standalone = installed2 || matchMedia("(display-mode: standalone)").matches;
    section.querySelector("[data-installed]").hidden = !standalone;
    section.querySelector("[data-install-help]").hidden = standalone;
    button2.hidden = standalone || !available;
  };
  button2.onclick = () => {
    const offer = available;
    available = void 0;
    redraw?.();
    if (offer) void offer.prompt().catch(() => void 0);
  };
  redraw();
}

// web/launcher/runtimes.ts
async function renderRuntimes(box) {
  box.replaceChildren((await fragment("/api/runtimes")).content);
  const versions = /* @__PURE__ */ new Map();
  function poll(row) {
    const id = row.dataset.runtime;
    const token = (versions.get(id) ?? 0) + 1;
    versions.set(id, token);
    if (row.hasAttribute("data-poll"))
      window.setTimeout(() => {
        if (row.closest("dialog[open]") && versions.get(id) === token) void refresh(row).catch(showError);
      }, 2e3);
  }
  async function refresh(row) {
    const id = row.dataset.runtime;
    const ticket = (versions.get(id) ?? 0) + 1;
    versions.set(id, ticket);
    const { content } = await fragment("/api/runtimes/" + encodeURIComponent(id));
    const next = content.querySelector("[data-runtime]");
    if (!row.isConnected || versions.get(id) !== ticket) return;
    if (row.isEqualNode(next)) {
      poll(row);
      return;
    }
    row.replaceWith(next);
    poll(next);
  }
  async function run(control, button2) {
    const row = control.closest("[data-runtime]");
    const id = row.dataset.runtime;
    versions.set(id, (versions.get(id) ?? 0) + 1);
    const base = "/api/runtimes/" + encodeURIComponent(id);
    const input = control.querySelector("input");
    button2.disabled = true;
    try {
      switch (control.dataset.command) {
        case "program":
        case "reset":
          await api(base + "/program", { program: input?.value.trim() ?? null }, "PUT");
          break;
        case "code":
          await api(base + "/sign-in/code", { code: input?.value });
          break;
        case "cancel":
          await api(base + "/sign-in", void 0, "DELETE");
          break;
        case "install":
          await api(base + "/install", {});
          break;
        default:
          await api(base + "/sign-in", { elsewhere: control.dataset.command === "elsewhere" });
      }
      await refresh(row);
    } catch (err) {
      showError(err);
      poll(row);
    } finally {
      button2.disabled = false;
    }
  }
  box.onclick = (e) => {
    if (e.target instanceof HTMLButtonElement && e.target.dataset.command) void run(e.target, e.target);
  };
  box.onsubmit = (e) => {
    e.preventDefault();
    if (e.target instanceof HTMLFormElement) void run(e.target, e.target.querySelector("button"));
  };
  box.querySelectorAll("[data-runtime]").forEach(poll);
}

// web/launcher/settings.ts
function settings(changed, parts = []) {
  const dialog = dialogById("settings");
  const body = byId("settings-body");
  let generation2 = 0;
  async function fill2() {
    const id = ++generation2;
    const { content } = await fragment("/api/launcher/settings");
    if (id !== generation2 || !dialog.open) return;
    const save2 = async (update) => {
      const saved = await api("/api/settings", update);
      changed(saved);
      return saved;
    };
    installWorkspace(content.querySelector("[data-install]"));
    connectors(content);
    const runtimes2 = content.querySelector("[data-runtimes]");
    for (const input of content.querySelectorAll("[data-suggestion]")) {
      input.onchange = async () => {
        input.disabled = true;
        const app = input.dataset.suggestion;
        try {
          await save2({ suggestions: app ? { app, on: input.checked } : { skalet: input.checked } });
        } catch (err) {
          input.checked = !input.checked;
          showError(err);
        } finally {
          input.disabled = false;
        }
      };
    }
    for (const part of parts) part.settings?.(content, save2);
    body.replaceChildren(content);
    await renderRuntimes(runtimes2);
  }
  byId("settings-button").onclick = () => {
    dialog.showModal();
    void fill2().catch(showError);
  };
}

// web/launcher/view-window.ts
function action(label, act2) {
  const node = el("button", { type: "button" }, label);
  node.addEventListener("click", act2);
  return node;
}
function viewWindow() {
  const shelf = byId("saved-views");
  const open = /* @__PURE__ */ new Map();
  const kept = keptViews();
  let active = "";
  const name = el("h2", { id: "view-title" });
  const tabs = el("nav", { "aria-label": "Open views", class: "view-tabs" });
  let content;
  const status = el("span", { role: "status" });
  const save2 = action("Keep view", () => {
    const value = open.get(active);
    if (!value) return;
    save2.disabled = true;
    void saveView(active, kept.has(active) ? null : value).then(controls, () => {
      status.textContent = "Could not save this view. It is still open.";
    }).finally(() => {
      save2.disabled = false;
    });
  });
  const menu = action("App menu", () => {
    dialog.close();
    const home = byId("app-menu");
    if (!home.hidden) home.click();
    else location.assign("/");
  });
  const close = action("Close", () => {
    open.delete(active);
    const next = open.keys().next();
    if (next.done) dialog.close();
    else present(next.value);
  });
  const dialog = el(
    "dialog",
    { id: "view-window", "aria-labelledby": "view-title" },
    el("header", { class: "dialog-head" }, name, menu, save2, close),
    tabs,
    status
  );
  document.body.append(dialog);
  function controls() {
    const current = open.get(active);
    name.textContent = current?.title ?? "";
    save2.textContent = kept.has(active) ? "Forget saved view" : "Keep view";
    tabs.hidden = open.size < 2;
    tabs.replaceChildren(
      ...[...open].map(([id, view]) => {
        const tab = action(view.title, () => present(id));
        if (id === active) tab.setAttribute("aria-current", "page");
        return tab;
      })
    );
    const available2 = new Map([...kept, ...open]);
    shelf.hidden = !available2.size;
    shelf.replaceChildren(
      el("h2", {}, open.size ? "Views" : "Kept views"),
      ...[...available2].map(([id, view]) => {
        const entry = action(view.title, () => {
          open.set(id, view);
          present(id);
        });
        if (kept.has(id)) entry.dataset.view = id;
        return entry;
      })
    );
    document.dispatchEvent(new Event("skalet:kept-views"));
  }
  function present(id) {
    const view = open.get(id);
    if (!view) return;
    active = id;
    status.textContent = "";
    content?.close();
    controls();
    content = viewFrames(view);
    dialog.insertBefore(content.grid, status);
    if (!dialog.open) dialog.showModal();
    content.show(true);
    close.focus();
  }
  dialog.addEventListener("cancel", (event) => {
    event.preventDefault();
    close.click();
  });
  dialog.addEventListener("close", () => {
    if (dialog.open) return;
    content?.close();
    content = void 0;
    active = "";
    controls();
  });
  document.addEventListener("skalet:saved-views", controls);
  window.addEventListener("pagehide", () => {
    content?.close();
    open.clear();
  });
  controls();
  return (view) => {
    const id = crypto.randomUUID();
    open.set(id, view);
    present(id);
  };
}

// web/launcher/assistant.ts
async function runtimes() {
  return api("/api/assistant/runtimes");
}
function parse(block) {
  let name = "message";
  const data = [];
  for (const line of block.split("\n")) {
    if (line.startsWith("event:")) name = line.slice(6).trim();
    else if (line.startsWith("data:")) data.push(line.slice(5).trim());
  }
  return { name, data: data.join("\n") };
}
function runTurn(request, events) {
  let turn = "";
  let stopped = false;
  const stop = () => {
    stopped = true;
    if (turn) void ownerFetch("/api/assistant/turns/" + turn, { method: "DELETE" }).catch(() => void 0);
  };
  const done = (async () => {
    const response = await ownerFetch("/api/assistant/turns", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(request)
    });
    if (!response.ok || !response.body) {
      const said = await response.json().catch(() => ({}));
      return { ok: false, text: "", error: said.error ?? "Skalet could not start the request." };
    }
    const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
    let buffered = "";
    for (; ; ) {
      const { value, done: ended } = await reader.read();
      if (ended) break;
      const chunk = value.replaceAll("\r\n", "\n");
      buffered += chunk;
      let from = Math.max(0, buffered.length - chunk.length - 1);
      let at2;
      while ((at2 = buffered.indexOf("\n\n", from)) >= 0) {
        const { name, data } = parse(buffered.slice(0, at2));
        buffered = buffered.slice(at2 + 2);
        from = 0;
        const value2 = data ? JSON.parse(data) : {};
        if (name === "turn" && typeof value2.turn === "string") {
          turn = value2.turn;
          if (stopped) stop();
        } else if (name === "text" && typeof value2.text === "string") events.text?.(value2.text);
        else if (name === "open" && typeof value2.url === "string") events.open?.(value2.url);
        else if (name === "view") {
          const view = readView(value2);
          if (view) events.view?.(view);
        } else if (name === "session" && typeof value2.session === "string") events.session?.(value2.session);
        else if (name === "done") return value2;
      }
    }
    return stopped ? { ok: false, text: "", cancelled: true } : { ok: false, text: "", error: "The request ended without its reply." };
  })();
  return { done, stop };
}

// web/launcher/composer-tools.ts
var RULES = "skalet";
var KEPT = "skalet.sidebar.runtime";
function fill(select, setting, fallback) {
  const options = setting?.options ?? [];
  select.replaceChildren(
    el("option", { value: "" }, fallback),
    ...options.map((option) => el("option", { value: option.value }, option.name))
  );
  select.hidden = options.length === 0;
}
function composerTools(tools) {
  const runtime = el("select", { class: "tool", "aria-label": "Who answers" });
  const model = el("select", { class: "tool", "aria-label": "Model" });
  const effort = el("select", { class: "tool", "aria-label": "Reasoning effort" });
  const stop = el("button", { type: "button", class: "composer-stop", "aria-label": "Stop", title: "Stop" }, "\u25A0");
  stop.hidden = true;
  tools.prepend(el("div", { class: "composer-controls" }, runtime, model, effort));
  tools.append(stop);
  let offered = [];
  let stopping = null;
  stop.addEventListener("click", () => stopping?.());
  function picked() {
    const chosen = offered.find((one) => one.id === runtime.value);
    fill(model, chosen?.model, "Default model");
    fill(effort, chosen?.effort, "Default effort");
  }
  runtime.addEventListener("change", () => {
    localStorage.setItem(KEPT, runtime.value);
    picked();
  });
  return {
    /** Asks the engine what it offers, and picks the runtime chosen last, else the first one ready. */
    async load() {
      const { runtimes: list, problem } = await runtimes();
      offered = list;
      runtime.replaceChildren(
        ...list.map((one) => {
          const option = el("option", { value: one.id }, one.ready ? one.name : one.name + " \xB7 not here");
          option.disabled = !one.ready;
          return option;
        }),
        el("option", { value: RULES }, "Skalet")
      );
      const ready = list.filter((one) => one.ready).map((one) => one.id);
      const kept = localStorage.getItem(KEPT);
      runtime.value = kept && (kept === RULES || ready.includes(kept)) ? kept : ready[0] ?? RULES;
      runtime.title = problem ?? (ready.length ? "" : "Sign in to Claude Code or Codex in Settings, and they answer here.");
      picked();
    },
    choice: () => ({ runtime: runtime.value || RULES, model: model.value, effort: effort.value }),
    /** Shows Stop while a turn runs, which stop ends; null when none does. */
    running(stop_) {
      stopping = stop_;
      stop.hidden = !stop_;
      tools.querySelector(".composer-send")?.toggleAttribute("hidden", Boolean(stop_));
    }
  };
}

// web/launcher/workspace.ts
var INPUT_MAX_PX = 168;
function mountWorkspace(aside, options) {
  const { labels } = options;
  const activity = labels.activity;
  const back = el("button", { type: "button", class: "side-back", "aria-label": labels.back }, "\u2039");
  const title2 = el("h2", { class: "side-title" }, activity);
  const header = el("header", { class: "side-head" }, back, title2);
  const list = el("nav", { class: "side-list", "aria-label": activity });
  const thread = el("div", { class: "side-thread", role: "log", "aria-label": "Conversation" });
  const input = el("textarea", {
    class: "composer-input",
    rows: "1",
    placeholder: labels.message,
    "aria-label": labels.message,
    maxlength: "500"
  });
  const send = el("button", { type: "submit", class: "composer-send", "aria-label": labels.send }, "\u2191");
  const tools = el("div", { class: "composer-tools" }, send);
  const form = el("form", { class: "composer", autocomplete: "off" }, input, tools);
  back.hidden = thread.hidden = true;
  aside.replaceChildren(header, list, thread, form);
  let selected;
  let pending = false;
  let errorLine;
  function showThread(name) {
    const active = document.activeElement;
    const hiding = name === null && active !== null && (active === back || thread.contains(active));
    list.hidden = name !== null;
    thread.hidden = back.hidden = name === null;
    title2.textContent = name ?? activity;
    if (hiding) (selected?.isConnected ? selected : list.querySelector("button") ?? input).focus();
  }
  function goBack() {
    showThread(null);
    options.onBack();
  }
  back.addEventListener("click", goBack);
  aside.addEventListener("keydown", (event) => {
    if (event.key !== "Escape" || event.isComposing || event.defaultPrevented || thread.hidden) return;
    event.preventDefault();
    goBack();
  });
  function resize() {
    if (!input.getClientRects().length) return;
    input.style.height = "auto";
    input.style.height = Math.min(input.scrollHeight, INPUT_MAX_PX) + "px";
  }
  function refresh() {
    send.disabled = pending || !input.value.trim();
    resize();
  }
  async function submit() {
    if (send.disabled) return;
    errorLine?.remove();
    pending = true;
    refresh();
    try {
      await options.onSend(input.value);
    } catch (error) {
      errorLine ??= el("p", { class: "composer-error", role: "alert" });
      errorLine.textContent = error instanceof Error ? error.message : String(error);
      form.append(errorLine);
    } finally {
      pending = false;
      refresh();
    }
  }
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    void submit();
  });
  input.addEventListener("input", refresh);
  input.addEventListener("keydown", (event) => {
    if (event.key !== "Enter" || event.shiftKey || event.isComposing || event.defaultPrevented) return;
    event.preventDefault();
    form.requestSubmit();
  });
  refresh();
  return {
    header,
    tools,
    input,
    showThread,
    setTasks(tasks) {
      list.replaceChildren(
        ...tasks.map((task) => {
          const button2 = el(
            "button",
            { type: "button", class: "side-task" },
            el("span", {}, task.title),
            task.status ? el("small", {}, task.status) : null
          );
          button2.addEventListener("click", () => {
            selected = button2;
            showThread(task.title);
            back.focus();
            options.onSelectTask(task.id);
          });
          return button2;
        })
      );
    },
    setMessages(messages) {
      const atEnd = thread.scrollHeight - thread.clientHeight - thread.scrollTop < 80;
      thread.replaceChildren(
        ...messages.map(
          (message) => el(
            "div",
            { class: "message", role: "article", "data-role": message.role, "aria-label": message.role },
            message.text,
            message.detail ? el("small", {}, message.detail) : null,
            message.link ? el("a", { href: message.link.href, target: "_blank", rel: "noopener" }, message.link.label) : null
          )
        )
      );
      if (atEnd) thread.scrollTop = thread.scrollHeight;
    },
    setDraft(value) {
      input.value = value;
      refresh();
    }
  };
}

// web/launcher/sidebar.ts
var SKALET = "skalet";
var POPPED_OUT = "/?sidebar";
function time(at2) {
  const when = new Date(at2);
  const today = when.toDateString() === (/* @__PURE__ */ new Date()).toDateString();
  return when.toLocaleString(void 0, today ? { timeStyle: "short" } : { dateStyle: "short", timeStyle: "short" });
}
function roundButton(label, text) {
  return el("button", { class: "round", type: "button", "aria-label": label, title: label }, text);
}
function sidebar(changed, parts = [], alone = false) {
  const showView = viewWindow();
  const button2 = byId("sidebar-button");
  const panel = byId("sidebar");
  const opened = /* @__PURE__ */ new Map();
  let showing = SKALET;
  const workspace = mountWorkspace(panel, {
    labels: { activity: "Sessions", back: "All sessions", message: "Ask Skalet to do something", send: "Send" },
    onSelectTask: (id) => void show(id).catch(showError),
    onBack: () => void list().catch(showError),
    onSend: async (draft) => {
      const choice = tools.choice();
      if (choice.runtime !== RULES) {
        await ask(draft.trim(), choice);
        return;
      }
      const answer = await api("/api/ask", { text: draft.trim() });
      workspace.setDraft("");
      if (answer.open) document.dispatchEvent(new CustomEvent("skalet:open-app", { detail: answer.open }));
      const sessions = await show(SKALET);
      const reply = sessions.find((one) => one.id === SKALET)?.entries.findLast((item) => item.kind === "reply");
      if (answer.open && reply) {
        opened.set(reply.at, answer.open);
        await show(SKALET);
      }
      changed();
    }
  });
  workspace.input.id = "ask";
  const tools = composerTools(workspace.tools);
  async function ask(text, choice) {
    workspace.setDraft("");
    const { sessions } = await api("/api/sessions");
    const before = (sessions.find((one) => one.id === SKALET)?.entries ?? []).map(message);
    const sent = { id: "sent", role: "user", text };
    let reply = { id: "reply", role: "assistant", text: "\u2026" };
    const draw = () => workspace.setMessages([...before, sent, reply]);
    draw();
    const kept = "skalet.sidebar.session." + choice.runtime;
    const session = localStorage.getItem(kept);
    let openedNow = "";
    const turn = runTurn(
      {
        runtime: choice.runtime,
        prompt: text,
        ...choice.model ? { model: choice.model } : {},
        ...choice.effort ? { effort: choice.effort } : {},
        ...session ? { session } : {}
      },
      {
        text: (said) => {
          reply = { ...reply, text: said };
          draw();
        },
        view: showView,
        open: (url) => {
          openedNow = url;
          document.dispatchEvent(new CustomEvent("skalet:open-app", { detail: url }));
        },
        session: (id) => localStorage.setItem(kept, id)
      }
    );
    tools.running(turn.stop);
    const end = await turn.done.finally(() => tools.running(null));
    if (end.ended === "session-not-found") localStorage.removeItem(kept);
    const after = await show(SKALET);
    const last = after.find((one) => one.id === SKALET)?.entries.findLast((item) => item.kind === "reply");
    if (openedNow && last) {
      opened.set(last.at, openedNow);
      await show(SKALET);
    }
    changed();
  }
  const chips = el("div", { class: "chips", role: "group", "aria-label": "Suggested messages" });
  panel.insertBefore(chips, panel.querySelector("form"));
  const close = () => {
    if (alone) {
      window.close();
      return;
    }
    panel.hidden = true;
    button2.setAttribute("aria-expanded", "false");
    button2.focus();
  };
  const closer = roundButton("Close the sidebar", "\u2715");
  closer.addEventListener("click", close);
  const popOut = roundButton("Pop out into its own window", "\u29C9");
  popOut.addEventListener("click", () => {
    window.open(POPPED_OUT, "skalet-sidebar", "popup,width=420,height=760");
    close();
  });
  workspace.header.append(...alone ? [closer] : [popOut, closer]);
  function message(item) {
    const id = item.at + item.kind;
    if (item.kind === "you") return { id, role: "user", text: item.text };
    if (item.kind === "reply") {
      const open = opened.get(item.at);
      return { id, role: "assistant", text: item.text, ...open ? { link: { href: open, label: "Open it" } } : {} };
    }
    return { id, role: "note", text: item.text, detail: item.kind + " \xB7 " + time(item.at) };
  }
  async function suggest() {
    chips.replaceChildren();
    if (showing !== SKALET) return;
    const [{ apps }, status] = await Promise.all([api("/api/apps"), api("/api/settings")]);
    const asks = [
      ...apps.slice(0, 2).map((app) => "Open " + app.name),
      ...parts.flatMap((part) => part.asks?.(status) ?? []),
      "What can you do?"
    ];
    chips.replaceChildren(
      ...asks.map((ask2) => {
        const chip = el("button", { type: "button", class: "chip" }, ask2);
        chip.addEventListener("click", () => {
          workspace.setDraft(ask2);
          workspace.input.form?.requestSubmit();
        });
        return chip;
      })
    );
  }
  async function show(id) {
    const { sessions } = await api("/api/sessions");
    showing = id;
    const session = sessions.find((one) => one.id === id);
    workspace.showThread(session?.title ?? "Skalet");
    const entries = session?.entries ?? [];
    workspace.setMessages(
      entries.length ? entries.map(message) : [
        {
          id: "empty",
          role: "note",
          text: id === SKALET ? "Ask for something below." : "Nothing has happened here yet."
        }
      ]
    );
    await suggest();
    return sessions;
  }
  async function list() {
    const { sessions } = await api("/api/sessions");
    showing = "";
    chips.replaceChildren();
    workspace.setTasks(
      sessions.map((session) => ({
        id: session.id,
        title: session.title || session.id,
        status: (session.entries.at(-1)?.text ?? "") + " \xB7 " + time(session.updated)
      }))
    );
  }
  const opening = () => Promise.all([list().then(() => show(SKALET)), tools.load()]).then(() => workspace.input.focus(), showError);
  if (alone) {
    panel.hidden = false;
    void opening();
    return;
  }
  button2.addEventListener("click", () => {
    if (!panel.hidden) {
      close();
      return;
    }
    panel.hidden = false;
    button2.setAttribute("aria-expanded", "true");
    void opening();
  });
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && !event.defaultPrevented && !panel.hidden && !document.querySelector("dialog[open]"))
      close();
  });
}

// web/launcher/suggestions.ts
var dismissed = /* @__PURE__ */ new Set();
async function showSuggestions(changed, app = "") {
  const bar = byId("suggestions");
  const { suggestions } = await api(
    "/api/suggestions" + (app ? "?app=" + encodeURIComponent(app) : "")
  );
  const shown = suggestions.filter((suggestion) => !dismissed.has(suggestion.id));
  bar.hidden = shown.length === 0;
  bar.replaceChildren(
    ...shown.map((suggestion) => {
      const item = el("div", { class: "suggestion" }, el("span", {}, suggestion.text));
      const action2 = suggestion.action;
      if (action2) {
        const run = el("button", { class: "primary" }, action2.label);
        run.addEventListener("click", () => {
          if ("open" in action2) {
            dialogById(action2.open).showModal();
            return;
          }
          run.disabled = true;
          api(action2.path, action2.body ?? {}, action2.method).then(
            () => {
              dismissed.add(suggestion.id);
              changed();
            },
            (error) => {
              showError(error);
              run.disabled = false;
            }
          );
        });
        item.append(run);
      }
      const aside = el("button", { "aria-label": "Put this suggestion aside" }, "\xD7");
      aside.addEventListener("click", () => {
        dismissed.add(suggestion.id);
        item.remove();
        bar.hidden = bar.childElementCount === 0;
      });
      item.append(aside);
      return item;
    })
  );
}

// web/launcher/main.ts
async function start(parts) {
  if ("serviceWorker" in navigator)
    void navigator.serviceWorker.register("/workspace-worker.js").catch(() => void 0);
  if (!await browserReady()) {
    const message = byId("status");
    message.textContent = "Use Open Skalet to authorize this browser.";
    const input = el("input", {
      type: "password",
      placeholder: "One-time code",
      "aria-label": "One-time code",
      autocomplete: "off",
      required: ""
    });
    const submit = el("button", { type: "submit" }, "Open workspace");
    const form = el(
      "form",
      { class: "browser-pair" },
      el(
        "p",
        {},
        "To authorize this window, run skalet open --pair on the workspace computer and paste the code here."
      ),
      input,
      submit
    );
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      const value = input.value.trim();
      input.value = "";
      void useTicket(value).then((ok) => {
        if (ok) {
          form.remove();
          message.textContent = "";
          void start(parts).catch(showError);
        } else message.textContent = "That code has expired or has already been used.";
      }).catch(showError);
    });
    message.after(form);
    return;
  }
  const health = await api("/api/health");
  const version = "Skalet " + health.skalet;
  byId("version").textContent = version;
  await workspaceReady();
  if (location.pathname + location.search === POPPED_OUT) {
    document.body.classList.add("alone");
    document.title = "Skalet \xB7 Sidebar";
    sidebar(() => void 0, parts, true);
    return;
  }
  doorPanel(byId("door-button"));
  workspacePages();
  document.addEventListener(
    "skalet:layout-save-failed",
    () => showError(new Error("The workspace could not save this layout."))
  );
  for (const part of parts) if (part.appActions) addAppActions(part.appActions);
  const refresh = () => {
    void renderApps(byId("apps")).catch(showError);
    void showSuggestions(refresh).catch(showError);
  };
  await renderApps(byId("apps"));
  watchApps(byId("apps"));
  addDialog(refresh);
  sidebar(refresh, parts);
  settings(refresh, parts);
  document.addEventListener("skalet:opened", (event) => {
    if (event instanceof CustomEvent && typeof event.detail === "string") {
      void showSuggestions(refresh, event.detail).catch(showError);
    }
  });
  await showSuggestions(refresh);
}

// web/launcher/inference.ts
async function renderInference(container) {
  const refresh = async () => container.replaceChildren((await fragment("/api/inference")).content);
  const run = async (button2, action2) => {
    button2.disabled = true;
    try {
      await action2();
      await refresh();
    } catch (err) {
      showError(err);
    } finally {
      button2.disabled = false;
    }
  };
  container.onclick = (e) => {
    const btn = e.target;
    if (!(btn instanceof HTMLButtonElement) || !btn.dataset.command) return;
    const row = btn.closest("[data-endpoint]");
    const path = "/api/inference/endpoints/" + encodeURIComponent(row.dataset.endpoint);
    const key = row.querySelector("input");
    switch (btn.dataset.command) {
      case "check":
        void run(btn, () => api(path + "/check", {}));
        break;
      case "remove":
        if (confirm("Remove " + row.dataset.name + "? Apps whose runtimes use its models go back to their own."))
          void run(btn, () => api(path, void 0, "DELETE"));
        break;
      default: {
        const value = btn.dataset.command === "clear" ? "" : key.value;
        if (!value && btn.dataset.command === "key") return;
        key.value = "";
        void run(btn, () => api(path, { key: value }, "PUT"));
      }
    }
  };
  container.onsubmit = (e) => {
    e.preventDefault();
    const form = e.target;
    if (!(form instanceof HTMLFormElement)) return;
    const btn = form.querySelector("button");
    if (form.hasAttribute("data-add")) {
      const data = new FormData(form);
      const value = (name) => {
        const field2 = data.get(name);
        return typeof field2 === "string" ? field2 : "";
      };
      const key = value("key");
      form.elements.namedItem("key").value = "";
      void run(
        btn,
        () => api("/api/inference/endpoints", {
          name: value("name").trim(),
          url: value("url").trim(),
          ...key ? { key } : {}
        })
      );
      return;
    }
    const choices = Array.from(form.querySelectorAll("fieldset"), (field2) => {
      const values = Array.from(field2.querySelectorAll("input:checked"), (i) => i.value);
      const fallback = field2.querySelector("select")?.value;
      return [
        field2.dataset.runtime,
        {
          allowed: values.map((v) => JSON.parse(v)),
          default: fallback && values.includes(fallback) ? JSON.parse(fallback) : null
        }
      ];
    });
    void run(
      btn,
      () => api(
        "/api/inference/apps/" + encodeURIComponent(form.dataset.app),
        { runtimes: Object.fromEntries(choices) },
        "PUT"
      )
    );
  };
  await refresh();
}

// web/launcher/parts/inference.ts
function inference() {
  return {
    settings: (panel) => {
      void renderInference(panel.querySelector("[data-inference]")).catch(showError);
    }
  };
}

// web/launcher/parts/network.ts
function network() {
  return {
    settings: (panel, save2) => {
      const input = panel.querySelector("#lan");
      const guests = panel.querySelector("[data-guests]");
      const local = panel.querySelector("[data-local]");
      input.onchange = async () => {
        input.disabled = true;
        try {
          const status = await save2({ lan: input.checked });
          const door = typeof status.door === "string" ? status.door : "";
          input.checked = status.lan === true;
          guests.hidden = !door;
          local.hidden = !!door;
          const link = guests.querySelector("a");
          link.href = door;
          link.textContent = door;
        } catch (err) {
          input.checked = !input.checked;
          showError(err);
        } finally {
          input.disabled = false;
        }
      };
    },
    asks: (status) => [status.lan === true ? "Keep guests out" : "Let guests in"],
    appActions: (app) => app.listeners.filter((listener) => listener.audience === "lan" && listener.url).map((listener) => ({
      label: "Copy the guests\u2019 address",
      run: () => navigator.clipboard.writeText(listener.url ?? "")
    }))
  };
}

// web/launcher/full.ts
start([network(), inference()]).catch(showError);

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
async function api(path3, body, method = body === void 0 ? "GET" : "POST") {
  const init = { method, headers: body === void 0 ? {} : { "content-type": "application/json" } };
  if (body !== void 0) init.body = JSON.stringify(body);
  const response = await fetch(path3, init);
  return readAnswer(response.status, await response.text());
}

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

// web/launcher/app-status.ts
function dotOf(app) {
  if (app.static || app.state !== "running") return null;
  if ((app.needs ?? 0) > 0) return { kind: "needs", label: "Needs you" };
  if ((app.busy ?? 0) > 0) return { kind: "working", label: "Working" };
  return { kind: "running", label: "Running" };
}
var shapeOf = (app) => JSON.stringify([
  app.id,
  app.name,
  app.version,
  app.description,
  app.icon,
  app.static,
  app.open,
  app.tools,
  app.toolsOn,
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
function icon(app) {
  const box = el("span", { class: "tile-icon", "aria-hidden": "true" });
  if (app.icon) box.append(el("img", { src: app.icon, alt: "" }));
  else {
    box.textContent = app.name.slice(0, 1).toUpperCase();
    box.style.setProperty("--hue", String(hue(app.id)));
  }
  return box;
}
function state(app) {
  if (app.state === "crashed") return ["Stopped after crashing", "crashed"];
  if (app.state === "starting") return ["Starting\u2026", ""];
  if (app.problem && app.state !== "running") return [app.problem, "crashed"];
  return ["", ""];
}
async function showLog(app) {
  const response = await fetch("/api/apps/" + app.id + "/log");
  const text = await response.text();
  const dialog = dialogById("log");
  dialog.querySelector("h2")?.replaceChildren(app.name + ": log");
  dialog.querySelector("pre")?.replaceChildren(text || "Nothing logged yet.");
  dialog.showModal();
}
function actions(app) {
  const list = [];
  const call = (route) => () => api("/api/apps/" + app.id + route, {});
  if (!app.static) {
    if (app.state === "running" || app.state === "starting") {
      list.push({ label: "Stop", run: call("/stop") }, { label: "Restart", run: call("/restart") });
    } else list.push({ label: "Start", run: call("/start") });
    list.push({ label: "Show its log", run: () => showLog(app) });
  }
  if (app.tools > 0)
    list.push({
      label: app.toolsOn ? "Stop my agents using its tools" : "Let my agents use its tools",
      run: () => api("/api/apps/" + app.id + "/tools", { on: !app.toolsOn })
    });
  for (const listener of app.listeners) {
    const url = listener.url;
    if (listener.audience === "lan" && url)
      list.push({ label: "Copy the guests\u2019 address", run: () => navigator.clipboard.writeText(url) });
  }
  list.push({
    label: "Remove\u2026",
    kind: "danger",
    run: async () => {
      if (confirm("Remove " + app.name + "? Its data is kept aside."))
        await api("/api/apps/" + app.id, void 0, "DELETE");
    }
  });
  return list;
}
var closeMenu = null;
document.addEventListener("click", (event) => {
  if (closeMenu && !event.composedPath().some((node) => node instanceof HTMLElement && node.classList.contains("menu")))
    closeMenu();
});
document.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && closeMenu) closeMenu();
});
function more(app, tile2, refresh) {
  const button3 = el(
    "button",
    {
      class: "more",
      type: "button",
      "aria-label": "More for " + app.name,
      "aria-haspopup": "menu",
      "aria-expanded": "false"
    },
    "\u22EF"
  );
  button3.addEventListener("click", (event) => {
    event.stopPropagation();
    const wasOpen = button3.getAttribute("aria-expanded") === "true";
    closeMenu?.();
    if (wasOpen) return;
    const menu = el("ul", { class: "menu", role: "menu", "aria-label": app.name });
    for (const action of actions(app)) {
      const item = el(
        "button",
        { type: "button", role: "menuitem", ...action.kind ? { class: action.kind } : {} },
        action.label
      );
      item.addEventListener("click", () => {
        closeMenu?.();
        action.run().then(refresh, showError);
      });
      menu.append(el("li", { role: "none" }, item));
    }
    tile2.append(menu);
    button3.setAttribute("aria-expanded", "true");
    closeMenu = () => {
      menu.remove();
      button3.setAttribute("aria-expanded", "false");
      closeMenu = null;
    };
    menu.querySelector("button")?.focus();
  });
  return button3;
}
function tile(app, refresh) {
  const item = el("li", { class: "tile", "data-app": app.id });
  const [said, kind] = state(app);
  const content = [
    icon(app),
    el("span", { class: "tile-name" }, app.name),
    el("span", { class: "tile-state " + kind }, said)
  ];
  const running = dot(app);
  if (app.open) {
    const open = el(
      "a",
      { class: "tile-open", href: app.open, target: "_blank", rel: "noopener", title: app.description },
      running,
      ...content
    );
    open.addEventListener("click", () => document.dispatchEvent(new CustomEvent("skalet:opened", { detail: app.id })));
    item.append(open);
  } else item.append(el("div", { class: "tile-open", title: app.description }, running, ...content));
  item.append(more(app, item, refresh));
  return item;
}
function addTile() {
  const open = el(
    "button",
    { class: "tile-open", type: "button" },
    el("span", { class: "tile-icon", "aria-hidden": "true" }, "+"),
    el("span", { class: "tile-name" }, "Add an app")
  );
  open.addEventListener("click", () => dialogById("add").showModal());
  return el("li", { class: "tile add" }, open);
}
var installed = [];
function installedApps() {
  return installed;
}
function dot(app) {
  const shown = dotOf(app);
  if (!shown) return null;
  return el("span", { class: "dot " + shown.kind, title: shown.label, role: "img", "aria-label": shown.label });
}
function draw(list, apps) {
  const refresh = () => void renderApps(list).catch(showError);
  installed = apps;
  list.replaceChildren(...apps.map((app) => tile(app, refresh)), addTile());
  document.dispatchEvent(new Event("skalet:apps"));
}
async function renderApps(list) {
  const { apps } = await api("/api/apps");
  draw(list, apps);
}
var LIVE_MS = 2e3;
async function lookAgain(list) {
  const { apps } = await api("/api/apps");
  if (!sameApps(installed, apps)) {
    draw(list, apps);
    return;
  }
  installed = apps;
  for (const app of apps) {
    const item = list.querySelector(`li[data-app="${CSS.escape(app.id)}"]`);
    const open = item?.querySelector(".tile-open");
    if (!item || !open) continue;
    item.querySelector(".dot")?.remove();
    const shown = dot(app);
    if (shown) open.prepend(shown);
    const [said, kind] = state(app);
    const line = item.querySelector(".tile-state");
    if (line) {
      line.textContent = said;
      line.className = "tile-state " + kind;
    }
  }
}
function watchApps(list) {
  let timer;
  const look = () => void lookAgain(list).catch(() => void 0);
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
    fetch("/api/apps", { method: "POST", headers: { "content-type": "application/gzip" }, body: chosen }).then(async (response) => {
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

// web/launcher/pages.ts
var NONE = { open: [], shown: null };
function readPages(value) {
  if (typeof value !== "object" || value === null) return NONE;
  const open = Reflect.get(value, "open");
  const shown = Reflect.get(value, "shown");
  if (!Array.isArray(open)) return NONE;
  const pages = open.filter(
    (page) => typeof page === "object" && page !== null && "origin" in page && typeof page.origin === "string" && "title" in page && typeof page.title === "string"
  );
  const list = pages.map(({ origin, title }) => ({ origin, title }));
  return { open: list, shown: typeof shown === "string" && list.some((page) => page.origin === shown) ? shown : null };
}
function appOf(origin, apps) {
  return apps.find(
    (app) => app.listeners.some((listener) => listener.url !== null && URL.parse(listener.url)?.origin === origin)
  );
}
function pageName(page, app) {
  return app?.name ?? (page.title || page.origin);
}

// web/launcher/tiles.ts
var MOST_PANES = 16;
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
var field = (value, name) => typeof value === "object" && value !== null ? Reflect.get(value, name) : void 0;
function readBox(value) {
  const [x, y, width, height] = ["x", "y", "width", "height"].map((name) => field(value, name));
  const fine = (n) => typeof n === "number" && Number.isFinite(n);
  if (!fine(x) || !fine(y) || !fine(width) || !fine(height) || width < 0 || height < 0) return void 0;
  return { x, y, width, height };
}
function readTiles(value) {
  const room = readBox(field(value, "room"));
  const panes = field(value, "panes");
  const separators = field(value, "separators");
  if (!room || !Array.isArray(panes) || !Array.isArray(separators) || panes.length > MOST_PANES) return NO_TILES;
  const readPane = (pane) => {
    const id = field(pane, "id");
    const origin = field(pane, "origin");
    const rect = readBox(field(pane, "rect"));
    if (typeof id !== "string" || origin !== null && typeof origin !== "string" || !rect) return void 0;
    return { id, origin, rect };
  };
  const readSeparator = (separator) => {
    const id = field(separator, "id");
    const dir = field(separator, "dir");
    const gap = readBox(field(separator, "gap"));
    const box = readBox(field(separator, "box"));
    if (typeof id !== "string" || dir !== "row" && dir !== "column" || !gap || !box) return void 0;
    return { id, dir, gap, box };
  };
  const read = panes.map(readPane);
  const lines = separators.map(readSeparator);
  if (read.some((pane) => !pane) || lines.some((line) => !line) || lines.length !== Math.max(0, read.length - 1))
    return NO_TILES;
  const focus = field(value, "focus");
  const kept = read.filter((pane) => pane !== void 0);
  return {
    visible: field(value, "visible") === true,
    lifted: field(value, "lifted") === true,
    focus: typeof focus === "string" && kept.some((pane) => pane.id === focus) ? focus : null,
    room,
    panes: kept,
    separators: lines.filter((line) => line !== void 0)
  };
}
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
function ratioAt(separator, x, y) {
  const { box, gap } = separator;
  const row2 = separator.dir === "row";
  const room = row2 ? box.width - gap.width : box.height - gap.height;
  const at2 = row2 ? x - box.x - gap.width / 2 : y - box.y - gap.height / 2;
  const ratio = room > 0 ? at2 / room : 0.5;
  return Math.min(1 - EDGE_RATIO, Math.max(EDGE_RATIO, ratio));
}
function focusedPane(tiles) {
  if (tiles.panes.length < 2) return void 0;
  return tiles.panes.find((pane) => pane.id === tiles.focus);
}

// web/launcher/stage.ts
var DRAGGED = "application/x-skalet-page";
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
  const views = /* @__PURE__ */ new Map();
  let current;
  let dragged = null;
  function line(id) {
    const known = lines.get(id);
    if (known) return known;
    const node = el("div", { class: "split-line", role: "separator", title: "Drag to resize. Double-click to even." });
    let frame = 0;
    let last;
    node.addEventListener("pointerdown", (event) => {
      if (event.button !== 0) return;
      event.preventDefault();
      node.setPointerCapture(event.pointerId);
      node.classList.add("dragging");
    });
    node.addEventListener("pointermove", (event) => {
      if (!node.hasPointerCapture(event.pointerId)) return;
      last = { x: event.clientX, y: event.clientY };
      if (frame) return;
      frame = requestAnimationFrame(() => {
        frame = 0;
        const separator = views.get(id);
        if (separator && last) ask({ do: "resize", split: id, ratio: ratioAt(separator, last.x, last.y) });
      });
    });
    const release = (event) => {
      if (node.hasPointerCapture(event.pointerId)) node.releasePointerCapture(event.pointerId);
      node.classList.remove("dragging");
    };
    node.addEventListener("pointerup", release);
    node.addEventListener("pointercancel", release);
    node.addEventListener("dblclick", () => ask({ do: "even", split: id }));
    lines.set(id, node);
    return node;
  }
  function empty(pane, tiles, open) {
    const shown = new Set(tiles.panes.map((each) => each.origin));
    const apps = installedApps();
    const choices = [];
    for (const page of open) {
      if (shown.has(page.origin)) continue;
      const button3 = el("button", { type: "button" }, pageName(page, appOf(page.origin, apps)));
      button3.addEventListener("click", () => ask({ do: "place", pane: pane.id, url: page.origin + "/" }));
      choices.push(button3);
    }
    const opened = new Set(open.map((page) => page.origin));
    for (const app of apps) {
      const origin = app.open ? URL.parse(app.open)?.origin : void 0;
      if (!app.open || !origin || opened.has(origin)) continue;
      const address = app.open;
      const button3 = el("button", { type: "button" }, app.name);
      button3.addEventListener("click", () => ask({ do: "place", pane: pane.id, url: address }));
      choices.push(button3);
    }
    const node = el(
      "div",
      { class: "split-empty", "data-pane": pane.id },
      el("p", {}, "Choose what this pane shows, or drag a tab here."),
      el("div", { class: "split-choices" }, ...choices)
    );
    node.addEventListener("pointerdown", () => ask({ do: "focus", pane: pane.id }));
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
      if (!event.dataTransfer?.types.includes(DRAGGED)) return;
      event.preventDefault();
      event.dataTransfer.dropEffect = "move";
      zone = pane ? zoneAt(box, event.clientX, event.clientY) : "middle";
      mark.hidden = false;
      at(mark, zoneBox(box, zone), box);
    });
    node.addEventListener("dragleave", () => {
      mark.hidden = true;
    });
    node.addEventListener("drop", (event) => {
      const origin = event.dataTransfer?.getData(DRAGGED) || dragged;
      if (!origin) return;
      event.preventDefault();
      dragged = null;
      ask(dropAction(pane, zone, origin));
    });
    return node;
  }
  function draw2(tiles, open) {
    current = tiles;
    root.hidden = !tiles.visible;
    if (!tiles.visible) return;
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
        const node = empty(pane, tiles, open);
        at(node, pane.rect, room);
        children.push(node);
      }
    views.clear();
    for (const separator of tiles.separators) {
      views.set(separator.id, separator);
      const node = line(separator.id);
      node.dataset.dir = separator.dir;
      node.setAttribute("aria-orientation", separator.dir === "row" ? "vertical" : "horizontal");
      at(node, separator.gap, room);
      if (!node.isConnected) lining.append(node);
    }
    for (const [id, node] of lines)
      if (!views.has(id)) {
        node.remove();
        lines.delete(id);
      }
    if (tiles.lifted) {
      if (tiles.panes.length === 0) drops.push(dropZone(void 0, room, room, "Drop here to show it"));
      for (const pane of tiles.panes)
        drops.push(dropZone(pane, pane.rect, room, pane.origin && names.get(pane.origin) || "Empty pane"));
    }
    under.replaceChildren(...children);
    above.replaceChildren(...drops);
  }
  return {
    draw: draw2,
    dragging: (origin) => {
      dragged = origin;
      if (origin === null && current?.lifted) ask({ do: "lift", on: false });
      if (origin !== null) ask({ do: "lift", on: true });
    }
  };
}

// web/launcher/desktop.ts
function connectAnother() {
  const value = Reflect.get(window, "skaletDesktop");
  if (typeof value !== "object" || value === null) return void 0;
  const connect = Reflect.get(value, "connect");
  return typeof connect === "function" ? (destination) => void Reflect.apply(connect, value, [destination]) : void 0;
}
function shell() {
  const value = Reflect.get(window, "skaletDesktop");
  if (typeof value !== "object" || value === null) return void 0;
  const calls = ["show", "close", "inset", "onPages"];
  return calls.every((name) => typeof Reflect.get(value, name) === "function") ? value : void 0;
}
function desktopPages() {
  const desktop = shell();
  if (!desktop) return;
  document.body.classList.add("desktop");
  const nav = byId("pages");
  const bar = byId("top");
  const side = byId("sidebar");
  let current = NONE;
  let tiles = NO_TILES;
  let held = null;
  const ask = (action) => desktop.tiles?.(action);
  const panes = desktop.tiles ? stage(ask) : void 0;
  const room = () => desktop.inset(bar.getBoundingClientRect().bottom, side.hidden ? 0 : side.offsetWidth);
  const menu = (origin, x, y) => ask({ do: "menu", origin, x: Math.max(0, Math.round(x)), y: Math.max(0, Math.round(y)) });
  const draw2 = () => {
    const { open, shown } = current;
    nav.hidden = open.length === 0;
    document.body.classList.toggle("showing", shown !== null);
    const at2 = (here) => here ? { "aria-current": "page" } : {};
    const apps = panes ? !tiles.visible : shown === null;
    const home = el("button", { class: "page", type: "button", ...at2(apps) }, el("span", {}, "Apps"));
    home.addEventListener("click", () => desktop.show(null));
    const items = open.map((page) => {
      const app = appOf(page.origin, installedApps());
      const name = pageName(page, app);
      const inPane = tiles.visible && tiles.panes.some((pane) => pane.origin === page.origin);
      const button3 = el(
        "button",
        {
          class: inPane ? "page in-pane" : "page",
          type: "button",
          title: name,
          ...at2(page.origin === shown),
          ...panes ? { draggable: "true" } : {}
        },
        app ? icon(app) : null,
        el("span", {}, name)
      );
      button3.addEventListener("click", () => desktop.show(page.origin));
      const close = el("button", { class: "page-close", type: "button", "aria-label": "Close " + name }, "\xD7");
      close.addEventListener("click", () => desktop.close(page.origin));
      if (!panes) return el("span", { class: "page-item" }, button3, close);
      button3.addEventListener("contextmenu", (event) => {
        event.preventDefault();
        menu(page.origin, event.clientX, event.clientY);
      });
      button3.addEventListener("dragstart", (event) => {
        event.dataTransfer?.setData(DRAGGED, page.origin);
        if (event.dataTransfer) event.dataTransfer.effectAllowed = "move";
        panes.dragging(page.origin);
      });
      button3.addEventListener("dragend", () => panes.dragging(null));
      const more2 = el(
        "button",
        { class: "page-more", type: "button", "aria-label": "More for " + name, "aria-haspopup": "menu" },
        "\u22EF"
      );
      more2.addEventListener("click", () => {
        const box = more2.getBoundingClientRect();
        menu(page.origin, box.left, box.bottom);
      });
      return el("span", { class: "page-item" }, button3, more2, close);
    });
    nav.replaceChildren(home, ...items);
    panes?.draw(tiles, open);
    room();
  };
  desktop.onPages((value) => {
    current = readPages(value);
    tiles = readTiles(typeof value === "object" && value !== null ? Reflect.get(value, "tiles") : void 0);
    draw2();
  });
  document.addEventListener("skalet:apps", draw2);
  new ResizeObserver(room).observe(bar);
  new ResizeObserver(room).observe(side);
  new MutationObserver(room).observe(side, { attributes: true, attributeFilter: ["hidden"] });
  const dialogs = [...document.querySelectorAll("dialog")];
  new MutationObserver(() => {
    const open = dialogs.some((dialog) => dialog.open);
    if (open && current.shown !== null) {
      held = current.shown;
      desktop.show(null);
    } else if (!open && held !== null) {
      desktop.show(held);
      held = null;
    }
  }).observe(document.body, { subtree: true, attributes: true, attributeFilter: ["open"] });
  room();
}

// web/launcher/inference-choices.ts
var RUNTIME_NAMES = { "claude-code": "Claude Code", codex: "Codex" };
var FORMAT_OF = { "claude-code": "anthropicMessages", codex: "openaiResponses" };
var NOT_SUPPORTED = "Not supported by Anthropic";
function supportedOn(runtime, model) {
  return runtime !== "claude-code" || model.toLowerCase().startsWith("claude");
}
function serves(formats) {
  const both = formats.anthropicMessages && formats.openaiResponses;
  if (both) return "Serves Claude Code and Codex.";
  if (formats.anthropicMessages) return "Serves Claude Code (Anthropic Messages).";
  if (formats.openaiResponses) return "Serves Codex (OpenAI Responses).";
  if (formats.chatCompletions)
    return "Serves neither: it speaks only OpenAI Chat Completions, which neither runtime speaks.";
  return "Serves neither: nothing either runtime speaks was found.";
}
function optionsFor(runtime, endpoints) {
  return endpoints.filter((e) => e.formats[FORMAT_OF[runtime]]).flatMap(
    (e) => e.models.map((m) => ({
      endpoint: e.id,
      endpointName: e.name,
      model: m.id,
      supported: supportedOn(runtime, m.id)
    }))
  );
}
var choiceKey = (c) => `${c.endpoint}\0${c.model}`;
function appBody(picked) {
  const runtimes2 = {};
  for (const [runtime, choice] of Object.entries(picked)) {
    const fallback = choice.default && choice.allowed.some((c) => choiceKey(c) === choiceKey(choice.default));
    runtimes2[runtime] = { allowed: choice.allowed, default: fallback ? choice.default : null };
  }
  return { runtimes: runtimes2 };
}
var SIZES = "Agents need a model of about 30B parameters with a context of 64K tokens or more, and good tool calling; a small model shows only that the wiring works.";
var GUIDES = [
  {
    name: "Ollama",
    address: "http://127.0.0.1:11434",
    serves: "Claude Code and Codex",
    notes: "Fetch a model with ollama pull, and give it a context of 64K or more (OLLAMA_CONTEXT_LENGTH)."
  },
  {
    name: "llama.cpp (llama-server)",
    address: "http://127.0.0.1:9931",
    serves: "Claude Code and Codex",
    notes: "Older builds listen on 8080. Tool calls need --jinja (on by default now); give it -c 65536."
  },
  {
    name: "vLLM",
    address: "http://127.0.0.1:8000",
    serves: "Claude Code and Codex",
    notes: 'Start it with --enable-auto-tool-choice and its model\u2019s --tool-call-parser; a served name without "/".'
  },
  {
    name: "LM Studio",
    address: "http://127.0.0.1:1234",
    serves: "Claude Code and Codex",
    notes: "Turn on its server (Developer, or lms server start)."
  },
  {
    name: "LocalAI",
    address: "http://127.0.0.1:8080",
    serves: "Claude Code and Codex",
    notes: "Its API key, when it has one set, is the endpoint\u2019s key."
  },
  {
    name: "SGLang",
    address: "http://127.0.0.1:30000",
    serves: "Claude Code; Codex for gpt-oss models",
    notes: "Tool calls need --tool-call-parser."
  },
  {
    name: "Foundry Local",
    address: "the address foundry service status gives",
    serves: "Codex",
    notes: "Its port changes: run foundry service status for it."
  },
  {
    name: "A company\u2019s gateway",
    address: "its https address, with the path it serves under",
    serves: "Claude Code on Claude models; Codex where it serves OpenAI Responses",
    notes: "Its key or token is the endpoint\u2019s key. A gateway in front of Claude is supported by Anthropic."
  }
];

// web/launcher/inference.ts
var path = (e, rest = "") => "/api/inference/endpoints/" + e.id + rest;
function button(label, run) {
  const node = el("button", { type: "button" }, label);
  node.addEventListener("click", () => {
    node.disabled = true;
    run().catch(showError).finally(() => {
      node.disabled = false;
    });
  });
  return node;
}
function endpointItem(e, again) {
  const key = el("input", { type: "password", placeholder: "A new key", autocomplete: "off", "aria-label": "Its key" });
  const models = e.models.length === 1 ? "1 model" : `${e.models.length} models`;
  return el(
    "li",
    {},
    el(
      "div",
      { class: "runtime-name" },
      el("strong", {}, e.name),
      el("span", { class: "pill" }, models),
      e.key ? el("span", { class: "pill" }, "With a key") : null
    ),
    el("p", { class: "muted" }, e.url),
    el("p", {}, serves(e.formats)),
    e.problem ? el("p", { class: "problem" }, e.problem) : null,
    el(
      "div",
      { class: "endpoint-actions" },
      button("Check again", () => api(path(e, "/check"), {}).then(again)),
      key,
      button(e.key ? "Replace the key" : "Give it a key", async () => {
        if (!key.value) return;
        await api(path(e), { key: key.value }, "PUT");
        await again();
      }),
      e.key ? button("Remove the key", () => api(path(e), { key: "" }, "PUT").then(again)) : null,
      button("Remove", async () => {
        if (!confirm(`Remove ${e.name}? Apps whose runtimes use its models go back to their own.`)) return;
        await api(path(e), void 0, "DELETE");
        await again();
      })
    )
  );
}
function addForm(again) {
  const name = el("input", {
    type: "text",
    id: "endpoint-name",
    placeholder: "Ollama on this computer",
    autocomplete: "off"
  });
  const url = el("input", {
    type: "text",
    id: "endpoint-url",
    placeholder: "http://127.0.0.1:11434",
    autocomplete: "off",
    spellcheck: "false"
  });
  const key = el("input", {
    type: "password",
    id: "endpoint-key",
    placeholder: "Only if it takes one",
    autocomplete: "off"
  });
  const form = el(
    "form",
    { class: "endpoint-form" },
    el("label", { for: "endpoint-name" }, "Name"),
    name,
    el("label", { for: "endpoint-url" }, "Address"),
    url,
    el("label", { for: "endpoint-key" }, "Key"),
    key,
    el("button", { type: "submit" }, "Add the endpoint")
  );
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    const body = { name: name.value.trim(), url: url.value.trim(), ...key.value ? { key: key.value } : {} };
    api("/api/inference/endpoints", body).then(again).catch(showError);
  });
  return form;
}
function guides() {
  return el(
    "details",
    {},
    el("summary", {}, "Addresses of common servers"),
    el(
      "p",
      { class: "muted" },
      "Skalet installs none of these and looks for none: add the one you run by its address."
    ),
    el(
      "ul",
      { class: "guides" },
      ...GUIDES.map(
        (g) => el(
          "li",
          {},
          el("strong", {}, g.name),
          " \xB7 ",
          el("code", {}, g.address),
          el("p", { class: "muted" }, `${g.serves}. ${g.notes}`)
        )
      )
    ),
    el("p", { class: "muted" }, SIZES)
  );
}
function runtimeChoices(runtime, endpoints, now) {
  const options = optionsFor(runtime, endpoints);
  const chosen = new Set(now.allowed.map((g) => choiceKey({ endpoint: g.provider, model: g.model })));
  const own = runtime === "claude-code" ? "Its own: Claude, through its sign-in" : "Its own: OpenAI, through its sign-in";
  const fallback = el(
    "select",
    { "aria-label": `${RUNTIME_NAMES[runtime]}'s default` },
    el("option", { value: "" }, own)
  );
  const boxes = options.map((o) => {
    const box = el("input", { type: "checkbox", value: choiceKey(o) });
    box.checked = chosen.has(choiceKey(o));
    const option = el("option", { value: choiceKey(o) }, `${o.model} \xB7 ${o.endpointName}`);
    if (now.default && choiceKey({ endpoint: now.default.provider, model: now.default.model }) === choiceKey(o))
      option.selected = true;
    fallback.append(option);
    return {
      choice: { endpoint: o.endpoint, model: o.model },
      box,
      node: el(
        "label",
        { class: "choice" },
        box,
        ` ${o.model} \xB7 ${o.endpointName}`,
        o.supported ? null : el("span", { class: "pill" }, NOT_SUPPORTED)
      )
    };
  });
  const read = () => {
    const allowed = boxes.filter((b) => b.box.checked).map((b) => b.choice);
    const picked = boxes.find((b) => choiceKey(b.choice) === fallback.value)?.choice ?? null;
    return { allowed, default: picked };
  };
  const node = el(
    "fieldset",
    {},
    el("legend", {}, RUNTIME_NAMES[runtime]),
    options.length ? null : el("p", { class: "muted" }, `No endpoint serves ${RUNTIME_NAMES[runtime]} yet.`),
    ...boxes.map((b) => b.node),
    options.length ? el("label", {}, "Default ", fallback) : null
  );
  return { node, read };
}
function appItem(app, endpoints, again) {
  const runtimes2 = Object.entries(app.runtimes).map(
    ([runtime, now]) => ({ runtime, ...runtimeChoices(runtime, endpoints, now) })
  );
  return el(
    "li",
    {},
    el("strong", {}, app.name),
    ...runtimes2.map((r) => r.node),
    button("Save", async () => {
      const picked = Object.fromEntries(runtimes2.map((r) => [r.runtime, r.read()]));
      await api("/api/inference/apps/" + app.id, appBody(picked), "PUT");
      await again();
    })
  );
}
async function renderInference(container) {
  const again = () => renderInference(container).catch(showError);
  const view = await api("/api/inference");
  container.replaceChildren(
    el(
      "p",
      { class: "muted" },
      "Endpoints for the runtimes\u2019 models besides Claude and OpenAI through their own sign-ins: a server on this computer or its network, or a company\u2019s gateway. Claude Code speaks Anthropic Messages, Codex OpenAI Responses."
    ),
    view.endpoints.length ? el("ul", { class: "runtimes" }, ...view.endpoints.map((e) => endpointItem(e, again))) : el("p", { class: "muted" }, "No endpoint yet."),
    addForm(again),
    guides(),
    view.apps.length ? el("ul", { class: "runtimes" }, ...view.apps.map((a) => appItem(a, view.endpoints, again))) : el("p", { class: "muted" }, "No app asks for a runtime yet.")
  );
}

// web/launcher/runtime-install.ts
var installNote = (maker) => `Skalet runs ${maker}'s own installer, as ${maker} publishes it.`;
function installStep(runtime) {
  const run = runtime.installRun;
  if (run?.state === "running") return { kind: "running", text: "Installing\u2026" };
  if (runtime.program) {
    if (run?.state === "done") return { kind: "done", text: `Installed with ${runtime.maker}'s own installer.` };
    return { kind: "none" };
  }
  if (!runtime.installable) return { kind: "none" };
  if (run?.state === "failed")
    return {
      kind: "failed",
      error: run.error ?? "The install didn't finish.",
      said: run.said,
      label: "Try again",
      note: installNote(runtime.maker)
    };
  return { kind: "offer", label: `Install ${runtime.name}`, note: installNote(runtime.maker) };
}

// web/launcher/runtimes.ts
var POLL_MS = 2e3;
var polls = /* @__PURE__ */ new Map();
var path2 = (runtime, rest = "") => "/api/runtimes/" + runtime.id + rest;
function summary(runtime) {
  if (runtime.signedIn) return el("span", { class: "pill yes" }, "Signed in.");
  if (runtime.installRun?.state === "running") return el("span", { class: "pill" }, "Installing\u2026");
  if (!runtime.program && runtime.installable) return el("span", { class: "pill" }, "Not installed.");
  if (runtime.problem) return el("span", { class: "problem" }, runtime.problem);
  return el(
    "span",
    { class: "pill" },
    runtime.signedIn === false ? "Not signed in." : "Whether you are signed in is unknown."
  );
}
function button2(label, run, kind = "") {
  const node = el("button", kind ? { class: kind } : {}, label);
  node.addEventListener("click", () => {
    node.disabled = true;
    run().catch((error) => {
      showError(error);
      node.disabled = false;
    });
  });
  return node;
}
function signInBox(runtime, signIn, show) {
  if (signIn.state === "failed") return el("p", { class: "problem" }, signIn.error ?? "The sign-in didn't finish.");
  if (signIn.state !== "waiting") return null;
  const box = el("div", { class: "sign-in" });
  box.append(
    signIn.url ? el(
      "p",
      {},
      "Sign in on ",
      el("a", { href: signIn.url, target: "_blank", rel: "noopener noreferrer" }, "its page"),
      signIn.elsewhere ? ", from any device." : "."
    ) : el("p", { class: "muted" }, "Waiting for its page\u2026")
  );
  if (signIn.userCode)
    box.append(el("p", {}, "Enter this code there: ", el("code", { class: "one-time" }, signIn.userCode)));
  if (signIn.takesCode) {
    const input = el("input", { type: "text", id: "code-" + runtime.id, autocomplete: "off", spellcheck: "false" });
    const send = el("button", { class: "primary", type: "submit" }, "Send");
    const form = el(
      "form",
      { class: "row" },
      el("label", { for: input.id }, "If the page shows a code, paste it here:"),
      input,
      send
    );
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      send.disabled = true;
      api(path2(runtime, "/sign-in/code"), { code: input.value }).then(
        () => poll(runtime.id, show, 300),
        (error) => {
          showError(error);
          send.disabled = false;
        }
      );
    });
    box.append(form);
  }
  box.append(button2("Cancel", () => api(path2(runtime, "/sign-in"), void 0, "DELETE").then(show)));
  return box;
}
function installBox(step) {
  const said = (text) => text ? el("pre", { class: "said" }, text) : null;
  switch (step.kind) {
    case "offer":
      return el("p", { class: "muted" }, step.note);
    case "running":
      return el(
        "p",
        { class: "working", role: "status" },
        el("span", { class: "spinner", "aria-hidden": "true" }),
        step.text
      );
    case "failed": {
      const box = el("div", { class: "sign-in" }, el("p", { class: "problem" }, step.error));
      if (step.said && step.said !== step.error)
        box.append(el("details", {}, el("summary", {}, "Details"), said(step.said)));
      box.append(el("p", { class: "muted" }, step.note));
      return box;
    }
    case "done":
      return el("p", { class: "muted" }, step.text);
    case "none":
      return null;
  }
}
function where(runtime, show) {
  const input = el("input", {
    type: "text",
    id: "program-" + runtime.id,
    spellcheck: "false",
    placeholder: "/full/path/to/" + runtime.id
  });
  const use = el("button", { type: "submit" }, "Use");
  const form = el("form", { class: "row" }, el("label", { for: input.id }, "Its program:"), input, use);
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    use.disabled = true;
    api(path2(runtime, "/program"), { program: input.value.trim() }, "PUT").then(show, (error) => {
      showError(error);
      use.disabled = false;
    });
  });
  const details = el(
    "details",
    {},
    el("summary", {}, runtime.program ? "Use another program" : "Show Skalet where it is"),
    form
  );
  if (runtime.chosen) {
    details.append(
      button2("Look for it again", () => api(path2(runtime, "/program"), { program: null }, "PUT").then(show))
    );
  }
  return details;
}
function row(runtime, show) {
  const name = el("div", { class: "runtime-name" }, el("strong", {}, runtime.name), summary(runtime));
  const about = runtime.program ? el("p", { class: "muted" }, (runtime.version ?? "") + " \xB7 " + runtime.program) : null;
  const buttons = el("div", { class: "row" });
  const waiting = runtime.signIn?.state === "waiting";
  const step = installStep(runtime);
  if (step.kind === "offer" || step.kind === "failed")
    buttons.append(button2(step.label, () => api(path2(runtime, "/install"), {}).then(show), "primary"));
  if (runtime.program && runtime.version && !runtime.signedIn && !waiting) {
    const start2 = (elsewhere) => () => api(path2(runtime, "/sign-in"), { elsewhere }).then(show);
    buttons.append(button2("Sign in", start2(false), "primary"));
    if (runtime.elsewhere) buttons.append(button2("Sign in from another device", start2(true)));
  }
  if (!runtime.program && step.kind !== "running") {
    buttons.append(
      el(
        "a",
        { href: runtime.install, target: "_blank", rel: "noopener noreferrer", class: "button" },
        step.kind === "none" ? "How to install" : "How to install it yourself"
      )
    );
  }
  const item = el("li", { id: "runtime-" + runtime.id }, name, about, buttons.childElementCount ? buttons : null);
  const installing = installBox(step);
  if (installing) item.append(installing);
  const signIn = runtime.signIn && signInBox(runtime, runtime.signIn, show);
  if (signIn) item.append(signIn);
  if (step.kind !== "running") item.append(where(runtime, show));
  return item;
}
var underWay = (runtime) => runtime.signIn?.state === "waiting" || runtime.installRun?.state === "running";
function poll(id, show, after = POLL_MS) {
  clearTimeout(polls.get(id));
  polls.set(
    id,
    setTimeout(() => {
      api("/api/runtimes/" + id).then(show, showError);
    }, after)
  );
}
async function renderRuntimes(box) {
  const { runtimes: runtimes2 } = await api("/api/runtimes");
  const show = (runtime) => {
    document.getElementById("runtime-" + runtime.id)?.replaceWith(row(runtime, show));
    if (underWay(runtime)) poll(runtime.id, show);
  };
  box.replaceChildren(el("ul", { class: "runtimes" }, ...runtimes2.map((runtime) => row(runtime, show))));
  for (const runtime of runtimes2) if (underWay(runtime)) poll(runtime.id, show);
}

// web/launcher/settings.ts
function group(title, ...children) {
  return el("section", { class: "group" }, el("h3", {}, title), ...children);
}
function toggle(id, label, on, save) {
  const input = el("input", { type: "checkbox", id, role: "switch" });
  input.checked = on;
  input.addEventListener("change", () => {
    const wanted = input.checked;
    save(wanted).catch((error) => {
      showError(error);
      input.checked = !wanted;
    });
  });
  return el("label", { class: "switch", for: id }, el("span", {}, label), input);
}
function doorLine(status) {
  return status.door ? el(
    "p",
    { class: "muted" },
    "Guests open ",
    el("a", { href: status.door, target: "_blank", rel: "noopener" }, status.door),
    "."
  ) : el("p", { class: "muted" }, "Only this device reaches Skalet.");
}
function another(connect) {
  const input = el("input", {
    type: "text",
    id: "another-skalet",
    placeholder: "user@host",
    autocomplete: "off",
    spellcheck: "false"
  });
  const form = el(
    "form",
    { class: "another" },
    el("label", { for: "another-skalet" }, "Its computer, as SSH reaches it:"),
    input,
    el("button", { type: "submit" }, "Connect")
  );
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    const destination = input.value.trim();
    if (destination) connect(destination);
  });
  return group(
    "Another Skalet",
    el("p", { class: "muted" }, "A Skalet on another computer opens in a window of its own, through SSH and your key."),
    form
  );
}
function settings(version, changed) {
  const dialog = dialogById("settings");
  const body = byId("settings-body");
  const runtimes2 = el("div", {}, el("p", { class: "muted" }, "Looking for them\u2026"));
  const inference = el("div", {}, el("p", { class: "muted" }, "Reading them\u2026"));
  const connect = connectAnother();
  async function fill2() {
    const status = await api("/api/settings");
    let door = doorLine(status);
    const save = async (update) => {
      const saved = await api("/api/settings", update);
      const line = doorLine(saved);
      door.replaceWith(line);
      door = line;
      changed(saved);
    };
    body.replaceChildren(
      group(
        "This network",
        toggle("lan", "Let devices on this network open guest apps", status.lan, (lan) => save({ lan })),
        door
      ),
      group(
        "Runtimes",
        el(
          "p",
          { class: "muted" },
          "Claude Code and Codex run agents for the apps that ask for them. Sign in to each once, here."
        ),
        runtimes2
      ),
      group("Inference", inference),
      group(
        "Suggestions",
        toggle(
          "suggestions-on",
          "Show suggestions at the bottom",
          status.suggestions,
          (suggestions) => save({ suggestions })
        )
      ),
      ...connect ? [another(connect)] : [],
      group("About", el("p", { class: "muted" }, status.name + " \xB7 " + version()))
    );
  }
  byId("settings-button").addEventListener("click", () => {
    dialog.showModal();
    fill2().catch(showError);
    renderRuntimes(runtimes2).catch(showError);
    renderInference(inference).catch(showError);
  });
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
    if (turn) void fetch("/api/assistant/turns/" + turn, { method: "DELETE" }).catch(() => void 0);
  };
  const done = (async () => {
    const response = await fetch("/api/assistant/turns", {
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
      buffered += value.replaceAll("\r\n", "\n");
      let at2;
      while ((at2 = buffered.indexOf("\n\n")) >= 0) {
        const { name, data } = parse(buffered.slice(0, at2));
        buffered = buffered.slice(at2 + 2);
        const value2 = data ? JSON.parse(data) : {};
        if (name === "turn" && typeof value2.turn === "string") {
          turn = value2.turn;
          if (stopped) stop();
        } else if (name === "text" && typeof value2.text === "string") events.text?.(value2.text);
        else if (name === "tool") {
          events.tool?.({
            tool: typeof value2.tool === "string" ? value2.tool : "",
            summary: typeof value2.summary === "string" ? value2.summary : ""
          });
        } else if (name === "open" && typeof value2.url === "string") events.open?.(value2.url);
        else if (name === "session" && typeof value2.session === "string") events.session?.(value2.session);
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
          const option = el(
            "option",
            { value: one.id },
            one.ready ? one.name : one.name + (one.signIn ? " \xB7 sign in in Settings" : " \xB7 not here")
          );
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
function mountWorkspace(aside, options = {}) {
  const labels = options.labels ?? {};
  const activity = labels.activity ?? "Activity";
  const back = el(
    "button",
    { type: "button", class: "side-back", "aria-label": labels.back ?? "Back to " + activity },
    "\u2039"
  );
  const title = el("h2", { class: "side-title" }, activity);
  const header = el("header", { class: "side-head" }, back, title);
  const list = el("nav", { class: "side-list", "aria-label": activity });
  const thread = el("div", { class: "side-thread", role: "log", "aria-label": "Conversation" });
  const input = el("textarea", {
    class: "composer-input",
    rows: "1",
    placeholder: labels.message ?? "Message\u2026",
    "aria-label": labels.message ?? "Message",
    maxlength: "500"
  });
  const send = el("button", { type: "submit", class: "composer-send", "aria-label": labels.send ?? "Send" }, "\u2191");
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
    title.textContent = name ?? activity;
    if (hiding) (selected?.isConnected ? selected : list.querySelector("button") ?? input).focus();
  }
  function goBack() {
    showThread(null);
    options.onBack?.();
  }
  back.addEventListener("click", goBack);
  aside.addEventListener("keydown", (event) => {
    if (event.key !== "Escape" || event.isComposing || event.defaultPrevented || thread.hidden) return;
    event.preventDefault();
    goBack();
  });
  function resize() {
    if (form.hidden || !input.getClientRects().length) return;
    input.style.height = "auto";
    input.style.height = Math.min(input.scrollHeight, INPUT_MAX_PX) + "px";
  }
  function refresh() {
    send.disabled = pending || !options.onSend || !input.value.trim();
    resize();
  }
  async function submit() {
    if (send.disabled || !options.onSend) return;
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
          const button3 = el(
            "button",
            { type: "button", class: "side-task" },
            el("span", {}, task.title),
            task.status ? el("small", {}, task.status) : null
          );
          button3.addEventListener("click", () => {
            selected = button3;
            showThread(task.title);
            back.focus();
            options.onSelectTask?.(task.id);
          });
          return button3;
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
    },
    setComposer(shown) {
      form.hidden = !shown;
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
function sidebar(changed, alone = false) {
  const button3 = byId("sidebar-button");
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
      if (answer.open) window.open(answer.open, "_blank", "noopener");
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
    const notes = [];
    let reply = { id: "reply", role: "assistant", text: "\u2026" };
    const draw2 = () => workspace.setMessages([...before, sent, ...notes, reply]);
    draw2();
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
          draw2();
        },
        tool: ({ tool, summary: summary2 }) => {
          notes.push({ id: "tool" + notes.length, role: "note", text: summary2 || tool });
          draw2();
        },
        open: (url) => {
          openedNow = url;
          window.open(url, "_blank", "noopener");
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
    button3.setAttribute("aria-expanded", "false");
    button3.focus();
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
      status.lan ? "Keep guests out" : "Let guests in",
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
  button3.addEventListener("click", () => {
    if (!panel.hidden) {
      close();
      return;
    }
    panel.hidden = false;
    button3.setAttribute("aria-expanded", "true");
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
      const action = suggestion.action;
      if (action) {
        const run = el("button", { class: "primary" }, action.label);
        run.addEventListener("click", () => {
          if ("open" in action) {
            dialogById(action.open).showModal();
            return;
          }
          run.disabled = true;
          api(action.path, action.body ?? {}, action.method).then(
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
function hideSuggestions() {
  const bar = byId("suggestions");
  bar.hidden = true;
  bar.replaceChildren();
}

// web/launcher/main.ts
async function start() {
  const [health, status] = await Promise.all([api("/api/health"), api("/api/settings")]);
  const version = "Skalet " + health.skalet;
  byId("version").textContent = version;
  if (location.pathname + location.search === POPPED_OUT) {
    document.body.classList.add("alone");
    document.title = "Skalet \xB7 Sidebar";
    sidebar(() => void 0, true);
    return;
  }
  desktopPages();
  let suggesting = status.suggestions;
  const refresh = () => {
    void renderApps(byId("apps")).catch(showError);
    if (suggesting) void showSuggestions(refresh).catch(showError);
  };
  await renderApps(byId("apps"));
  watchApps(byId("apps"));
  addDialog(refresh);
  sidebar(refresh);
  settings(
    () => version,
    (saved) => {
      suggesting = saved.suggestions;
      if (!suggesting) hideSuggestions();
      refresh();
    }
  );
  document.addEventListener("skalet:opened", (event) => {
    if (suggesting && event instanceof CustomEvent && typeof event.detail === "string") {
      void showSuggestions(refresh, event.detail).catch(showError);
    }
  });
  if (suggesting) await showSuggestions(refresh);
}
start().catch(showError);

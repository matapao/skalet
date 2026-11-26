// web/shared/api.ts
var ApiError = class extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
  status;
};
async function api(path, body, method = body === void 0 ? "GET" : "POST") {
  const init = { method, headers: body === void 0 ? {} : { "content-type": "application/json" } };
  if (body !== void 0) init.body = JSON.stringify(body);
  const response = await fetch(path, init);
  const text = await response.text();
  let value = null;
  try {
    value = text ? JSON.parse(text) : null;
  } catch {
    throw new ApiError(response.status, "Skalet sent an answer that is not JSON.");
  }
  if (!response.ok) {
    const message = value && typeof value === "object" && "error" in value && typeof value.error === "string" ? value.error : "Skalet could not complete that request.";
    throw new ApiError(response.status, message);
  }
  return value;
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

// web/launcher/apps.ts
function icon(app) {
  const box = el("span", { class: "icon", "aria-hidden": "true" });
  if (app.icon) box.append(el("img", { src: app.icon, alt: "" }));
  else box.textContent = app.name.slice(0, 1).toUpperCase();
  return box;
}
function action(label, run, refresh, kind = "") {
  const button = el("button", kind ? { class: kind } : {}, label);
  button.addEventListener("click", () => {
    button.disabled = true;
    run().then(refresh, (error) => {
      showError(error);
      button.disabled = false;
    });
  });
  return button;
}
function row(app, refresh) {
  const guests = app.listeners.filter((listener) => listener.audience === "lan" && listener.url).map((listener) => el("p", { class: "muted" }, "Guests: ", el("a", { href: listener.url ?? "" }, listener.url ?? "")));
  const about = el(
    "div",
    {},
    el("strong", {}, app.name),
    " ",
    el("small", { class: "muted" }, app.version + (app.static ? "" : " \xB7 " + app.state)),
    el("p", { class: "muted" }, app.description),
    ...guests,
    app.problem ? el("p", { class: "problem" }, app.problem) : null
  );
  const buttons = el("div", { class: "row" });
  if (app.open) buttons.append(el("a", { href: app.open, target: "_blank", rel: "noopener", class: "button primary" }, "Open"));
  if (!app.static) {
    buttons.append(app.state === "running" || app.state === "starting" ? action("Stop", () => api("/api/apps/" + app.id + "/stop", {}), refresh) : action("Start", () => api("/api/apps/" + app.id + "/start", {}), refresh));
    buttons.append(action("Log", async () => {
      const response = await fetch("/api/apps/" + app.id + "/log");
      const pre = el("pre", { class: "log" }, await response.text() || "Nothing logged yet.");
      about.append(pre);
    }, () => void 0));
  }
  buttons.append(action("Remove", async () => {
    if (!confirm("Remove " + app.name + "? Its data is kept aside.")) return;
    await api("/api/apps/" + app.id, void 0, "DELETE");
  }, refresh, "danger"));
  return el("li", {}, icon(app), about, buttons);
}
async function renderApps(box) {
  const refresh = () => void renderApps(box).catch(showError);
  const { apps } = await api("/api/apps");
  const list = apps.length ? el("ul", { class: "apps" }, ...apps.map((app) => row(app, refresh))) : el("p", { class: "muted" }, "No apps are installed yet.");
  const file = el("input", { type: "file", accept: ".tgz,application/gzip", id: "package" });
  file.addEventListener("change", () => {
    const chosen = file.files?.[0];
    if (!chosen) return;
    fetch("/api/apps", { method: "POST", headers: { "content-type": "application/gzip" }, body: chosen }).then(async (response) => {
      if (!response.ok) throw new Error((await response.json()).error ?? "The install failed.");
      refresh();
    }).catch(showError);
  });
  const install = el(
    "div",
    { class: "row install" },
    el("label", { for: "package" }, "Install a package (.tgz)"),
    file,
    el("small", { class: "muted" }, "or ", el("code", {}, "skalet install <folder>"))
  );
  box.replaceChildren(list, install);
}

// web/launcher/main.ts
function renderNetwork(status) {
  const box = byId("network");
  const toggle = el("input", { type: "checkbox", id: "lan" });
  toggle.checked = status.lan;
  toggle.addEventListener("change", () => {
    toggle.disabled = true;
    api("/api/settings", { lan: toggle.checked }).then((changed) => {
      renderNetwork(changed);
      void renderApps(byId("apps")).catch(showError);
    }, (error) => {
      showError(error);
      toggle.checked = !toggle.checked;
      toggle.disabled = false;
    });
  });
  const label = el("label", { for: "lan" }, "Let devices on this network open guest apps");
  const door = status.door ? el("p", {}, "Guests open ", el("a", { href: status.door }, status.door), ".") : el("p", { class: "muted" }, "Only this device reaches Skalet.");
  box.replaceChildren(el("div", { class: "row" }, toggle, label), door);
}
async function start() {
  const [health, status] = await Promise.all([api("/api/health"), api("/api/settings")]);
  byId("name").textContent = health.name;
  byId("version").textContent = "Skalet " + health.skalet;
  document.title = health.name;
  renderNetwork(status);
  await renderApps(byId("apps"));
}
start().catch(showError);

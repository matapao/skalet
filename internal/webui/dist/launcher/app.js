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

// web/launcher/main.ts
function renderNetwork(status) {
  const box = byId("network");
  const toggle = el("input", { type: "checkbox", id: "lan" });
  toggle.checked = status.lan;
  toggle.addEventListener("change", () => {
    toggle.disabled = true;
    api("/api/settings", { lan: toggle.checked }).then(renderNetwork, (error) => {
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
  byId("apps").replaceChildren(el("p", { class: "muted" }, "No apps are installed yet."));
}
start().catch(showError);

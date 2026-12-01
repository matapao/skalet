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
  const response = await fetch(path, init);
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

// web/door/main.ts
async function start() {
  const listing = await api("/api/door");
  byId("name").textContent = listing.name;
  document.title = listing.name;
  const apps = listing.apps.length ? el(
    "ul",
    { class: "apps" },
    ...listing.apps.map(
      (app) => el(
        "li",
        {},
        el("span", { class: "icon", "aria-hidden": "true" }, app.name.slice(0, 1).toUpperCase()),
        el("a", { href: app.url }, app.name),
        el("span")
      )
    )
  ) : el("p", { class: "muted" }, "No apps are open to guests here yet.");
  byId("apps").replaceChildren(apps);
}
start().catch(showError);

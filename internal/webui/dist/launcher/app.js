// web/shared/api.ts
var ApiError = class extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
  status;
};
async function api(path2, body, method = body === void 0 ? "GET" : "POST") {
  const init = { method, headers: body === void 0 ? {} : { "content-type": "application/json" } };
  if (body !== void 0) init.body = JSON.stringify(body);
  const response = await fetch(path2, init);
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
  const button2 = el("button", kind ? { class: kind } : {}, label);
  button2.addEventListener("click", () => {
    button2.disabled = true;
    run().then(refresh, (error) => {
      showError(error);
      button2.disabled = false;
    });
  });
  return button2;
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
  if (app.open) {
    const open = el("a", { href: app.open, target: "_blank", rel: "noopener", class: "button primary" }, "Open");
    open.addEventListener("click", () => document.dispatchEvent(new CustomEvent("skalet:opened", { detail: app.id })));
    buttons.append(open);
  }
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
  const list2 = apps.length ? el("ul", { class: "apps" }, ...apps.map((app) => row(app, refresh))) : el("p", { class: "muted" }, "No apps are installed yet.");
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
  box.replaceChildren(list2, install);
}

// web/launcher/harnesses.ts
var POLL_MS = 2e3;
var polls = /* @__PURE__ */ new Map();
var path = (harness, rest = "") => "/api/harnesses/" + harness.id + rest;
function summary(harness) {
  if (harness.signedIn) return "Signed in.";
  if (harness.problem) return harness.problem;
  return harness.signedIn === false ? "Not signed in." : "Whether you are signed in is unknown.";
}
function button(label, run, kind = "") {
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
function signInBox(harness, signIn, show) {
  if (signIn.state === "failed") return el("p", { class: "problem" }, signIn.error ?? "The sign-in didn't finish.");
  if (signIn.state !== "waiting") return null;
  const box = el("div", { class: "sign-in" });
  box.append(signIn.url ? el(
    "p",
    {},
    "Sign in on ",
    el("a", { href: signIn.url, target: "_blank", rel: "noopener noreferrer" }, "its page"),
    signIn.elsewhere ? ", from any device." : "."
  ) : el("p", { class: "muted" }, "Waiting for its page\u2026"));
  if (signIn.userCode) box.append(el("p", {}, "Enter this code there: ", el("code", { class: "one-time" }, signIn.userCode)));
  if (signIn.takesCode) {
    const input = el("input", { type: "text", id: "code-" + harness.id, autocomplete: "off", spellcheck: "false" });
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
      api(path(harness, "/sign-in/code"), { code: input.value }).then(() => poll(harness.id, show, 300), (error) => {
        showError(error);
        send.disabled = false;
      });
    });
    box.append(form);
  }
  box.append(button("Cancel", () => api(path(harness, "/sign-in"), void 0, "DELETE").then(show)));
  return box;
}
function where(harness, show) {
  const input = el("input", { type: "text", id: "program-" + harness.id, spellcheck: "false", placeholder: "/full/path/to/" + harness.id });
  const use = el("button", { type: "submit" }, "Use");
  const form = el("form", { class: "row" }, el("label", { for: input.id }, "Its program:"), input, use);
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    use.disabled = true;
    api(path(harness, "/program"), { program: input.value.trim() }, "PUT").then(show, (error) => {
      showError(error);
      use.disabled = false;
    });
  });
  const details = el("details", {}, el("summary", {}, harness.program ? "Use another program" : "Show Skalet where it is"), form);
  if (harness.chosen) {
    details.append(button("Look for it again", () => api(path(harness, "/program"), { program: null }, "PUT").then(show)));
  }
  return details;
}
function row2(harness, show) {
  const about = el(
    "div",
    {},
    el("strong", {}, harness.name),
    " ",
    el("span", {}, summary(harness)),
    harness.program ? el("p", { class: "muted" }, (harness.version ?? "") + " \xB7 " + harness.program) : null
  );
  const buttons = el("div", { class: "row" });
  const waiting = harness.signIn?.state === "waiting";
  if (harness.program && harness.version && !harness.signedIn && !waiting) {
    const start2 = (elsewhere) => () => api(path(harness, "/sign-in"), { elsewhere }).then(show);
    buttons.append(button("Sign in", start2(false), "primary"));
    if (harness.elsewhere) buttons.append(button("Sign in from another device", start2(true)));
  }
  if (!harness.program) {
    buttons.append(el("a", { href: harness.install, target: "_blank", rel: "noopener noreferrer", class: "button" }, "How to install"));
  }
  const item = el("li", { id: "harness-" + harness.id }, about, buttons);
  const signIn = harness.signIn && signInBox(harness, harness.signIn, show);
  if (signIn) item.append(signIn);
  item.append(where(harness, show));
  return item;
}
function poll(id, show, after = POLL_MS) {
  clearTimeout(polls.get(id));
  polls.set(id, setTimeout(() => {
    api("/api/harnesses/" + id).then(show, showError);
  }, after));
}
async function renderHarnesses(box) {
  const { harnesses } = await api("/api/harnesses");
  const show = (harness) => {
    document.getElementById("harness-" + harness.id)?.replaceWith(row2(harness, show));
    if (harness.signIn?.state === "waiting") poll(harness.id, show);
  };
  box.replaceChildren(el("ul", { class: "harnesses" }, ...harnesses.map((harness) => row2(harness, show))));
  for (const harness of harnesses) if (harness.signIn?.state === "waiting") poll(harness.id, show);
}

// web/launcher/sessions.ts
var time = (at) => new Date(at).toLocaleString(void 0, { dateStyle: "short", timeStyle: "short" });
function thread(panel, session, back) {
  const entries = session.entries.length ? el("ol", { class: "thread" }, ...session.entries.map((entry) => el(
    "li",
    {},
    el("span", { class: "badge " + entry.kind }, entry.kind),
    " ",
    entry.text,
    " ",
    el("time", { datetime: entry.at }, time(entry.at))
  ))) : el("p", { class: "muted" }, "Nothing has happened here yet.");
  const backButton = el("button", {}, "\u2190 All sessions");
  backButton.addEventListener("click", back);
  panel.replaceChildren(el("div", { class: "row" }, backButton), el("h2", {}, session.title), entries);
  backButton.focus();
}
async function list(panel, onSuggestions) {
  const [{ sessions }, status] = await Promise.all([
    api("/api/sessions"),
    api("/api/settings")
  ]);
  const items = sessions.length ? el("ul", { class: "sessions" }, ...sessions.map((session) => {
    const open = el(
      "button",
      { class: "session" },
      el("strong", {}, session.title || session.id),
      el("small", { class: "muted" }, (session.entries.at(-1)?.text ?? "") + " \xB7 " + time(session.updated))
    );
    open.addEventListener("click", () => thread(panel, session, () => void list(panel, onSuggestions).catch(showError)));
    return el("li", {}, open);
  })) : el("p", { class: "muted" }, "No sessions yet.");
  const toggle = el("input", { type: "checkbox", id: "suggestions-on" });
  toggle.checked = status.suggestions;
  toggle.addEventListener("change", () => {
    api("/api/settings", { suggestions: toggle.checked }).then((changed) => onSuggestions(changed.suggestions), showError);
  });
  panel.replaceChildren(
    el("h2", {}, "Sessions"),
    items,
    el("div", { class: "row footer" }, toggle, el("label", { for: "suggestions-on" }, "Show suggestions at the bottom"))
  );
}
function sessionsButton(onSuggestions) {
  const button2 = byId("sessions-button");
  const panel = byId("sessions");
  const close = () => {
    panel.hidden = true;
    button2.setAttribute("aria-expanded", "false");
  };
  button2.addEventListener("click", () => {
    if (!panel.hidden) {
      close();
      return;
    }
    panel.hidden = false;
    button2.setAttribute("aria-expanded", "true");
    list(panel, onSuggestions).then(() => panel.querySelector("button")?.focus(), showError);
  });
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && !panel.hidden) {
      close();
      button2.focus();
    }
  });
  document.addEventListener("click", (event) => {
    const path2 = event.composedPath();
    if (!panel.hidden && !path2.includes(panel) && !path2.includes(button2)) close();
  });
}

// web/launcher/suggestions.ts
var dismissed = /* @__PURE__ */ new Set();
async function showSuggestions(changed, app = "") {
  const bar = byId("suggestions");
  const { suggestions } = await api("/api/suggestions" + (app ? "?app=" + encodeURIComponent(app) : ""));
  const shown = suggestions.filter((suggestion) => !dismissed.has(suggestion.id));
  bar.hidden = shown.length === 0;
  bar.replaceChildren(...shown.map((suggestion) => {
    const item = el("div", { class: "suggestion" }, el("span", {}, suggestion.text));
    const action2 = suggestion.action;
    if (action2) {
      const run = el("button", { class: "primary" }, action2.label);
      run.addEventListener("click", () => {
        run.disabled = true;
        api(action2.path, action2.body ?? {}, action2.method).then(() => {
          dismissed.add(suggestion.id);
          changed();
        }, (error) => {
          showError(error);
          run.disabled = false;
        });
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
  }));
}
function hideSuggestions() {
  const bar = byId("suggestions");
  bar.hidden = true;
  bar.replaceChildren();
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
  void renderHarnesses(byId("harnesses")).catch(showError);
  await renderApps(byId("apps"));
  let suggesting = status.suggestions;
  const refresh = () => {
    void renderApps(byId("apps")).catch(showError);
    if (suggesting) void showSuggestions(refresh).catch(showError);
  };
  sessionsButton((on) => {
    suggesting = on;
    if (on) void showSuggestions(refresh).catch(showError);
    else hideSuggestions();
  });
  document.addEventListener("skalet:opened", (event) => {
    if (suggesting && event instanceof CustomEvent && typeof event.detail === "string") {
      void showSuggestions(refresh, event.detail).catch(showError);
    }
  });
  if (suggesting) await showSuggestions(refresh);
}
start().catch(showError);

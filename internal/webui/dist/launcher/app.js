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
async function api(path2, body, method = body === void 0 ? "GET" : "POST") {
  const init = { method, headers: body === void 0 ? {} : { "content-type": "application/json" } };
  if (body !== void 0) init.body = JSON.stringify(body);
  const response = await fetch(path2, init);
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
  const button2 = el(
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
  button2.addEventListener("click", (event) => {
    event.stopPropagation();
    const wasOpen = button2.getAttribute("aria-expanded") === "true";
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
    button2.setAttribute("aria-expanded", "true");
    closeMenu = () => {
      menu.remove();
      button2.setAttribute("aria-expanded", "false");
      closeMenu = null;
    };
    menu.querySelector("button")?.focus();
  });
  return button2;
}
function tile(app, refresh) {
  const item = el("li", { class: "tile", "data-app": app.id });
  const [said, kind] = state(app);
  const content = [
    icon(app),
    el("span", { class: "tile-name" }, app.name),
    el("span", { class: "tile-state " + kind }, said)
  ];
  const running = !app.static && app.state === "running" ? el("span", { class: "dot", title: "Running" }) : null;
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
async function renderApps(list) {
  const refresh = () => void renderApps(list).catch(showError);
  const { apps } = await api("/api/apps");
  list.replaceChildren(...apps.map((app) => tile(app, refresh)), addTile());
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

// web/launcher/harnesses.ts
var POLL_MS = 2e3;
var polls = /* @__PURE__ */ new Map();
var path = (harness, rest = "") => "/api/harnesses/" + harness.id + rest;
function summary(harness) {
  if (harness.signedIn) return el("span", { class: "pill yes" }, "Signed in.");
  if (harness.problem) return el("span", { class: "problem" }, harness.problem);
  return el(
    "span",
    { class: "pill" },
    harness.signedIn === false ? "Not signed in." : "Whether you are signed in is unknown."
  );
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
      api(path(harness, "/sign-in/code"), { code: input.value }).then(
        () => poll(harness.id, show, 300),
        (error) => {
          showError(error);
          send.disabled = false;
        }
      );
    });
    box.append(form);
  }
  box.append(button("Cancel", () => api(path(harness, "/sign-in"), void 0, "DELETE").then(show)));
  return box;
}
function where(harness, show) {
  const input = el("input", {
    type: "text",
    id: "program-" + harness.id,
    spellcheck: "false",
    placeholder: "/full/path/to/" + harness.id
  });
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
  const details = el(
    "details",
    {},
    el("summary", {}, harness.program ? "Use another program" : "Show Skalet where it is"),
    form
  );
  if (harness.chosen) {
    details.append(
      button("Look for it again", () => api(path(harness, "/program"), { program: null }, "PUT").then(show))
    );
  }
  return details;
}
function row(harness, show) {
  const name = el("div", { class: "harness-name" }, el("strong", {}, harness.name), summary(harness));
  const about = harness.program ? el("p", { class: "muted" }, (harness.version ?? "") + " \xB7 " + harness.program) : null;
  const buttons = el("div", { class: "row" });
  const waiting = harness.signIn?.state === "waiting";
  if (harness.program && harness.version && !harness.signedIn && !waiting) {
    const start2 = (elsewhere) => () => api(path(harness, "/sign-in"), { elsewhere }).then(show);
    buttons.append(button("Sign in", start2(false), "primary"));
    if (harness.elsewhere) buttons.append(button("Sign in from another device", start2(true)));
  }
  if (!harness.program) {
    buttons.append(
      el(
        "a",
        { href: harness.install, target: "_blank", rel: "noopener noreferrer", class: "button" },
        "How to install"
      )
    );
  }
  const item = el("li", { id: "harness-" + harness.id }, name, about, buttons.childElementCount ? buttons : null);
  const signIn = harness.signIn && signInBox(harness, harness.signIn, show);
  if (signIn) item.append(signIn);
  item.append(where(harness, show));
  return item;
}
function poll(id, show, after = POLL_MS) {
  clearTimeout(polls.get(id));
  polls.set(
    id,
    setTimeout(() => {
      api("/api/harnesses/" + id).then(show, showError);
    }, after)
  );
}
async function renderHarnesses(box) {
  const { harnesses: harnesses2 } = await api("/api/harnesses");
  const show = (harness) => {
    document.getElementById("harness-" + harness.id)?.replaceWith(row(harness, show));
    if (harness.signIn?.state === "waiting") poll(harness.id, show);
  };
  box.replaceChildren(el("ul", { class: "harnesses" }, ...harnesses2.map((harness) => row(harness, show))));
  for (const harness of harnesses2) if (harness.signIn?.state === "waiting") poll(harness.id, show);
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
function settings(version, changed) {
  const dialog = dialogById("settings");
  const body = byId("settings-body");
  const harnesses2 = el("div", {}, el("p", { class: "muted" }, "Looking for them\u2026"));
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
        "Harnesses",
        el(
          "p",
          { class: "muted" },
          "Claude Code and Codex run agents for the apps that ask for them. Sign in to each once, here."
        ),
        harnesses2
      ),
      group(
        "Suggestions",
        toggle(
          "suggestions-on",
          "Show suggestions at the bottom",
          status.suggestions,
          (suggestions) => save({ suggestions })
        )
      ),
      group("About", el("p", { class: "muted" }, status.name + " \xB7 " + version()))
    );
  }
  byId("settings-button").addEventListener("click", () => {
    dialog.showModal();
    fill2().catch(showError);
    renderHarnesses(harnesses2).catch(showError);
  });
}

// web/launcher/assistant.ts
async function harnesses() {
  return api("/api/assistant/harnesses");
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
      let at;
      while ((at = buffered.indexOf("\n\n")) >= 0) {
        const { name, data } = parse(buffered.slice(0, at));
        buffered = buffered.slice(at + 2);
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
var KEPT = "skalet.sidebar.harness";
function fill(select, setting, fallback) {
  const options = setting?.options ?? [];
  select.replaceChildren(
    el("option", { value: "" }, fallback),
    ...options.map((option) => el("option", { value: option.value }, option.name))
  );
  select.hidden = options.length === 0;
}
function composerTools(tools) {
  const harness = el("select", { class: "tool", "aria-label": "Who answers" });
  const model = el("select", { class: "tool", "aria-label": "Model" });
  const effort = el("select", { class: "tool", "aria-label": "Reasoning effort" });
  const stop = el("button", { type: "button", class: "composer-stop", "aria-label": "Stop", title: "Stop" }, "\u25A0");
  stop.hidden = true;
  tools.prepend(el("div", { class: "composer-controls" }, harness, model, effort));
  tools.append(stop);
  let offered = [];
  let stopping = null;
  stop.addEventListener("click", () => stopping?.());
  function picked() {
    const chosen = offered.find((one) => one.id === harness.value);
    fill(model, chosen?.model, "Default model");
    fill(effort, chosen?.effort, "Default effort");
  }
  harness.addEventListener("change", () => {
    localStorage.setItem(KEPT, harness.value);
    picked();
  });
  return {
    /** Asks the engine what it offers, and picks the harness chosen last, else the first one ready. */
    async load() {
      const { harnesses: list, problem } = await harnesses();
      offered = list;
      harness.replaceChildren(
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
      harness.value = kept && (kept === RULES || ready.includes(kept)) ? kept : ready[0] ?? RULES;
      harness.title = problem ?? (ready.length ? "" : "Sign in to Claude Code or Codex in Settings, and they answer here.");
      picked();
    },
    choice: () => ({ harness: harness.value || RULES, model: model.value, effort: effort.value }),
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
            options.onSelectTask?.(task.id);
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
function time(at) {
  const when = new Date(at);
  const today = when.toDateString() === (/* @__PURE__ */ new Date()).toDateString();
  return when.toLocaleString(void 0, today ? { timeStyle: "short" } : { dateStyle: "short", timeStyle: "short" });
}
function roundButton(label, text) {
  return el("button", { class: "round", type: "button", "aria-label": label, title: label }, text);
}
function sidebar(changed, alone = false) {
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
      if (choice.harness !== RULES) {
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
    const draw = () => workspace.setMessages([...before, sent, ...notes, reply]);
    draw();
    const kept = "skalet.sidebar.session." + choice.harness;
    const session = localStorage.getItem(kept);
    let openedNow = "";
    const turn = runTurn(
      {
        harness: choice.harness,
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
        tool: ({ tool, summary: summary2 }) => {
          notes.push({ id: "tool" + notes.length, role: "note", text: summary2 || tool });
          draw();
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
      const action = suggestion.action;
      if (action) {
        const run = el("button", { class: "primary" }, action.label);
        run.addEventListener("click", () => {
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
  byId("name").textContent = health.name;
  byId("version").textContent = version;
  document.title = health.name;
  if (location.pathname + location.search === POPPED_OUT) {
    document.body.classList.add("alone");
    document.title = health.name + " \xB7 Sidebar";
    sidebar(() => void 0, true);
    return;
  }
  let suggesting = status.suggestions;
  const refresh = () => {
    void renderApps(byId("apps")).catch(showError);
    if (suggesting) void showSuggestions(refresh).catch(showError);
  };
  await renderApps(byId("apps"));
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

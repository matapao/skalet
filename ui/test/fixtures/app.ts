// A host's renderer code using the UI's public browser entry and a component of its own.
// Bundled for the browser tests by pnpm build:test. app.html draws one view, shell.html a whole shell.
import {
  css,
  html,
  defineComponent,
  drawSurface,
  mountView,
  mountShell,
  uiCatalog,
  drawKind,
  panelView,
  defineUiElements,
  type ShellOptions,
  type View,
  type ShellHandle,
  type ShellState,
  type ShellCommand,
  type ShellEvent,
  type PaneDrawer,
  type SurfaceUpdate,
} from '@skalet/ui';
import { mountFjord, NYNORSK } from '../../examples/own-look.js';
import { Progress } from '../../examples/progress-component.js';
import { mountWorkspace, type ShellSkin } from '@skalet/ui';
import { browserPane, type BrowserIO } from '@skalet/ui/renderer/browser';
import { setMarkdownRenderer } from '@a2ui/web_core/v0_9/basic_catalog';

// the host's own component for its "heat" card: one cell per row, drawn from the exact rows the UI binds to it
const Heat = defineComponent({
  name: 'Heat',
  tag: 'x-heat',
  props: { rows: 'value', label: 'string', value: 'string' },
  styles: css`.cell { display: inline-block; margin-right: 7px; }`, // the host's own styles, scoped to its element
  render: (p) =>
    html`<div class="heat">${(p.rows as Record<string, unknown>[]).map((r) => html`<span class="cell">${String(r[p.label])}: ${String(r[p.value])}</span>`)}</div>`,
});

// a host's own pane, as an app draws a terminal or a browser: it writes into the pane's body, and keeps the boxes it is told
const hosted: { view: string; box: { x: number; y: number; w: number; h: number } | null }[] = [];
let destroyed = 0;
const terminalPane: PaneDrawer = ({ body, view }) => {
  const t = document.createElement('pre');
  t.className = 'x-term';
  t.tabIndex = 0;
  t.textContent = `host pane ${view.name}`;
  body.append(t); // takes the keyboard, as a terminal does
  return {
    place: (box) => hosted.push({ view: view.name, box }),
    destroy: () => {
      destroyed++;
    },
  };
};

// a host's browser pane, drawn as pictures of the page: what the pane sends the host is kept, for the test to read
const browserCalls: Record<string, unknown>[] = [];
const browserIO: BrowserIO = {
  state: async () => ({
    url: 'http://localhost:9/',
    title: 'Page',
    loading: false,
    back: false,
    forward: false,
    shared: false,
    owner: 'person',
  }),
  onState: () => () => {},
  navigate: async () => null,
  go: async () => null,
  share: async () => false,
  place: (name, box) => {
    browserCalls.push({ place: name, shown: !!box });
  },
  frames: () => () => {},
  input: (name, e) => {
    browserCalls.push({ input: name, ...e });
  },
  point: () => new Promise(() => {}),
  stopPointing: (name) => {
    browserCalls.push({ stopPointing: name });
  },
};

const HostText = defineComponent({
  name: 'Text',
  tag: 'host-text',
  props: { text: 'string', variant: 'string' },
  render: (p) => html`<span class="host-text">${String(p.text ?? '')}</span>`,
});
// a host's own drawing of the table card, by the one registration for any card
const HostTable = drawKind('table', {
  tag: 'host-table',
  render: (p) =>
    html`<table class="host-table">${(p.rows ?? []).map((r) => html`<tr>${(p.table?.fields ?? []).map((_, c) => html`<td>${r[`c${c}`]}</td>`)}</tr>`)}</table>`,
});
const catalogMounts = new Map<string, () => void>();
let unmount: (() => void) | undefined;
let shell: ShellHandle | undefined;
const events: ShellEvent[] = [],
  asked: string[] = [];
const app = {
  mountWorkspace,
  drawSurface,
  uiCatalog,
  // a renderer the page sets for its own A2UI, as a host may: it must never reach the UI's surfaces
  pageMarkdown() {
    setMarkdownRenderer((text) => Promise.resolve(`<b class="page-markdown">${text}</b>`));
  },
  mount(view: View) {
    unmount?.();
    unmount = mountView(document.getElementById('view')!, view, { components: [Heat] });
  },
  // a host that draws views itself and passes what the person does to the session, as the window's events
  mountRouted(view: View) {
    unmount?.();
    unmount = mountView(document.getElementById('view')!, view, {
      components: [Heat],
      theme: true,
      onEvent: (e) => events.push(e),
    });
  },
  drawRouted(view: View) {
    unmount?.();
    unmount = drawSurface(document.getElementById('view')!, view, 'wide', { onEvent: (e) => events.push(e) });
  },
  unmount() {
    unmount?.();
    unmount = undefined;
  },
  // a host that draws a basic component its own way, under the basic component's name
  // a view in the theme, with a host's tokens and a mode pinned; and one in a shadow root of the host's
  mountThemed(view: View, tokens: Record<string, string>, dark = false) {
    unmount?.();
    const host = document.getElementById('view')!;
    if (dark) host.dataset.theme = 'dark';
    else delete host.dataset.theme;
    unmount = mountView(host, view, { theme: true, tokens, components: [Heat] });
  },
  mountInShadow(view: View) {
    unmount?.();
    const outer = document.getElementById('view')!;
    const shadow = outer.shadowRoot ?? outer.attachShadow({ mode: 'open' });
    shadow.replaceChildren();
    const inner = document.createElement('div');
    inner.id = 'inner';
    shadow.append(inner);
    unmount = mountView(inner, view, { theme: true });
  },
  // a shell as a host builds it of its parts: what it draws, its breakpoints, its height
  shellWith(options: ShellOptions) {
    shell?.destroy();
    shell = mountShell(document.getElementById('shell')!, { ...options, onEvent: (e) => events.push(e) });
  },
  // The UI's elements, as a host from any framework puts them in its page
  element(tag: 'ui-view' | 'ui-panel', view: View, panel?: string) {
    defineUiElements();
    const host = document.getElementById('view') ?? document.getElementById('shell')!;
    let el: (HTMLElement & { view?: View }) | null = host.querySelector(tag);
    if (!el) {
      el = document.createElement(tag);
      el.addEventListener('ui-event', (e) => events.push((e as CustomEvent).detail));
      host.replaceChildren(el);
    }
    if (panel) el.setAttribute('panel', panel);
    el.view = view;
  },
  mountHostTable(view: View) {
    unmount?.();
    unmount = mountView(document.getElementById('view')!, view, { components: [HostTable], theme: true });
  },
  // one panel of a view, drawn on its own where the host wants it
  drawPanel(view: View, panel: string, title?: boolean) {
    unmount?.();
    unmount = drawSurface(document.getElementById('view')!, panelView(view, panel, { title })!, 'wide', {
      onEvent: (e) => events.push(e),
    });
  },
  mountReplaced(view: View) {
    unmount?.();
    unmount = mountView(document.getElementById('view')!, view, { components: [HostText] });
  },
  catalog(id: string, view: View, options: Parameters<typeof mountView>[2]) {
    catalogMounts.get(id)?.();
    catalogMounts.set(id, mountView(document.getElementById(id)!, view, options));
    return Object.fromEntries(
      Array.from(uiCatalog().components.values(), (c) => [c.name, (c as { tagName: string }).tagName]),
    );
  },
  metrics(value: Parameters<ShellHandle['metrics']>[0]) {
    shell!.metrics(value);
  },
  width(px: number) {
    document.getElementById('view')!.style.width = `${px}px`;
  },
  // the shell: what the person's window would be; its events are kept for the test to hand to the UI server
  shell(
    theme?: 'light' | 'dark' | 'auto',
    progress = false,
    metrics?: Parameters<ShellHandle['metrics']>[0],
    locale?: string,
    sources?: string[],
  ) {
    shell?.destroy();
    shell = mountShell(document.getElementById('shell')!, {
      components: progress ? [Heat, Progress] : [Heat],
      theme,
      metrics,
      locale,
      sources,
      onEvent: (e) => events.push(e),
      panes: { terminal: terminalPane },
    });
  },
  hosted() {
    return { boxes: hosted.splice(0), destroyed };
  },
  // a shell with a browser pane, and what a host may give it: its look, and an action's icon (its markup, as given)
  hostShell(o: { tokens?: ShellSkin; icon?: string } = {}) {
    shell?.destroy();
    shell = mountShell(document.getElementById('shell')!, {
      tokens: o.tokens,
      onEvent: (e) => events.push(e),
      actions: o.icon ? [{ id: 'mine', title: 'Mine', icon: o.icon, where: 'bar', run: () => {} }] : [],
      panes: { terminal: terminalPane, browser: browserPane(browserIO) },
    });
  },
  browserCalls() {
    return browserCalls.splice(0);
  },
  destroy() {
    shell?.destroy();
    shell = undefined;
  },
  // the same, in a host's own look (examples/own-look.ts): its tokens, words, buttons and component
  fjord(theme?: 'light' | 'dark' | 'auto') {
    shell?.destroy();
    shell = mountFjord(document.getElementById('shell')!, {
      theme,
      onEvent: (e) => events.push(e),
      ask: (t) => asked.push(t),
    });
  },
  theme(t: 'light' | 'dark' | 'auto') {
    shell!.theme(t);
  },
  locale(tag?: string) {
    shell!.locale(tag);
  },
  // The UI's look with the host's words, and without the host's component: the note for a missing component, in its words
  nynorsk() {
    shell?.destroy();
    shell = mountShell(document.getElementById('shell')!, {
      components: [Heat],
      labels: NYNORSK,
      onEvent: (e) => events.push(e),
    });
  },
  command(c: ShellCommand) {
    return shell!.command(c);
  },
  asked() {
    return asked.splice(0);
  },
  view(v: View) {
    shell!.view(v);
  },
  surface(u: SurfaceUpdate) {
    shell!.surface(u);
  }, // or what changed in it, as onSurface sends it
  app(view: string, panel: string, msg: unknown) {
    shell!.app(view, panel, msg);
  }, // The UI server's answers to an MCP App
  state(s: ShellState) {
    shell!.state(s);
  },
  events() {
    return events.splice(0);
  },
  placement() {
    return shell!.placement();
  },
};
/** What the browser tests reach on the fixtures' pages, as window.app (test/globals.d.ts). */
export type FixtureApp = typeof app;
window.app = app;

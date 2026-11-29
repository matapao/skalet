// Drawing one view, on the A2UI Lit renderer: the basic catalog, plus Page and the components a host adds.
// Runs in a browser (an Electron window, a web app); the host bundles it with its own renderer code.
import { css, html } from 'lit';
import { keyed } from 'lit/directives/keyed.js';
import type { Catalog } from '@a2ui/web_core/v0_9';
import { basicCatalog, type LitComponentApi } from '@a2ui/lit/v0_9';
import type { Surface } from '../a2ui.js';
import { withinSurfaceLimits } from '../surface-limits.js';
import { guardA2uiArrays } from './a2ui-limits.js';
import { framesLeaving } from './dom.js';
import { renderSnapshot, releaseSurface } from './surface-runtime.js';
import { actionEvent, routeBlockActions, stopBlockActions } from './surface-events.js';
import type { WindowEvent } from '../shell-types.js';
import { BASIC_CATALOG, UI_CATALOG } from '../catalog-id.js';
import type { RendererCapabilities } from '../capabilities.js';
import { rootOf, useTheme, useMetricStyles } from './theme.js';
import { skinCss, type ShellSkin } from './skin.js';
import { setMetrics, type ViewMetrics } from './metrics.js';
import { setPictureSources } from './picture-sources.js';

export { UI_CATALOG };
export type { Surface };
/** Where a shown value is, for the window to read back after drawing (ui's a2ui.ts makes these): in a list at a row's
 *  data path, in a tab (tab: its place), or a page's or app's frame (frame), whose size and load are read, not its text. */
import type { Probe } from '../window-reports.js'; // one shape, the compiler's and the window's
export type { Probe };
/** What the window read back for one probe: the text (null where nothing was found), whether it is in sight in the pane,
 *  and for a frame its size as drawn and whether it has loaded. */
export type ReadBack = {
  i: number;
  text: string | null;
  visible: boolean;
  frame?: { w: number; h: number; loaded: boolean };
};
export type View = {
  name: string;
  wide: Surface;
  compact: Surface;
  seq?: number;
  probes?: { wide: Probe[]; compact: Probe[] };
};

import { defineComponent, type UiComponent } from './define.js';
export { defineComponent, type UiComponent };
import { BLOCK_COMPONENTS } from './blocks.js';
import { KIND_DEFAULTS } from './kinds.js';

/** A frame's address: http or https, and one the browser can read; undefined otherwise. */
function frameUrl(value: unknown): URL | undefined {
  if (typeof value !== 'string' || !/^https?:\/\//i.test(value)) return undefined;
  try {
    return new URL(value);
  } catch {
    return undefined;
  }
}
const SAME_ORIGIN_PAGE =
  "This page has the window's own origin, so it is not shown: it would have the window's rights.";

/** A web page in a frame of its own origin (the page host's), sandboxed: scripts run, nothing reaches the app. Never a
 *  page of the window's own origin, whose script could lift its frame's sandbox. What it sends (task.send) goes through
 *  the shell, which knows the frame by its panel. A static page (static) is drawn in a frame of its own where nothing
 *  runs at all (sandbox=""), made with its sandbox before its address is set, so it holds from its first load. */
export const Page = defineComponent({
  name: 'Page',
  tag: 'ui-page',
  props: { url: 'string', height: 'number', title: 'string', panel: 'string', static: 'boolean', none: 'string' },
  styles: css`:host { display: block; } iframe { background: var(--v-pane, #fff); }`,
  render: (p, element) => {
    const address = frameUrl(p.url),
      own = !!address && address.origin === element.ownerDocument.defaultView?.origin;
    const url = address && !own ? String(p.url) : undefined;
    if (!url) return html`<p>${own ? SAME_ORIGIN_PAGE : String(p.none ?? 'No page to show.')}</p>`;
    const style = `display:block;width:100%;border:0;height:var(--ui-page-h, ${Number(p.height) || 480}px)`;
    return p.static === true
      ? html`<iframe sandbox="" src=${url} title=${String(p.title ?? 'page')} data-page-panel=${String(p.panel ?? '')} style=${style} allow="fullscreen" referrerpolicy="no-referrer"></iframe>`
      : html`<iframe src=${url} title=${String(p.title ?? 'page')} data-page-panel=${String(p.panel ?? '')} style=${style} sandbox="allow-scripts allow-same-origin allow-forms allow-pointer-lock" allow="fullscreen; gamepad; autoplay" referrerpolicy="origin"></iframe>`;
  },
});

/** An MCP App: its server's own HTML, in a frame of its own origin with no same-origin rights; it talks to the host
 *  only through postMessage, which the shell carries to the UI server and back. */
export const McpApp = defineComponent({
  name: 'McpApp',
  tag: 'ui-app',
  props: { resource: 'string', url: 'string', height: 'number', title: 'string', panel: 'string', none: 'string' },
  styles: css`:host { display: block; }`,
  render: (p) => {
    const url = frameUrl(p.url) ? String(p.url) : undefined;
    return url
      ? keyed(
          url,
          html`<iframe src=${url} title=${String(p.title ?? 'app')} data-app-resource=${String(p.resource)} data-app-panel=${String(p.panel ?? '')} style=${`display:block;width:100%;border:0;height:var(--ui-page-h, ${Number(p.height) || 420}px)`} sandbox="allow-scripts allow-forms" referrerpolicy="no-referrer"></iframe>`,
        )
      : html`<p>${String(p.none ?? 'No app to show.')}</p>`;
  },
});

/** What this window draws, to say when its session opens (open's renderer): A2UI's basic catalog and the UI's, with
 *  every component the UI's has, the built-in cards' own among them, and the host's (which draw in place of the UI's of
 *  the same name). Each view is then compiled to it. */
export const capabilitiesOf = (components: UiComponent[] = []): RendererCapabilities => ({
  a2ui: 'v0.9',
  catalogs: [UI_CATALOG, BASIC_CATALOG],
  components: [...new Set(uiCatalog(components).components.keys())],
});

export const uiCatalog = (components: UiComponent[] = []) =>
  basicCatalog.derive({
    catalogId: UI_CATALOG,
    components: [
      ...basicCatalog.components.keys(),
      ...([Page, McpApp, ...BLOCK_COMPONENTS, ...KIND_DEFAULTS, ...components] as LitComponentApi[]),
    ],
  });
/** The basic catalog as this window draws it: a host's component of a basic component's name in its place, so that
 *  it draws on a surface of basic parts alone too (whose catalog is the basic one), as on any other. */
const basicWith = (components: UiComponent[]) => {
  const own = new Map(
    components.filter((c) => basicCatalog.components.has(c.name)).map((c) => [c.name, c as LitComponentApi]),
  );
  return own.size
    ? basicCatalog.withEntries(
        [...basicCatalog.components.values()].map((c) => own.get(c.name) ?? c),
        [...basicCatalog.functions.values()],
      )
    : basicCatalog;
};
const catalogs = new WeakMap<UiComponent[], Catalog<LitComponentApi>[]>();
const knownNames = new WeakMap<UiComponent[], Set<string>>();
const NONE: UiComponent[] = [];

/** A surface without the view's own title and subtitle: in a shell, the pane's title bar shows them. */
export function withoutHead(surface: Surface): Surface {
  const drop = new Set(['title', 'subtitle']);
  return surface.map((m) => {
    const u = (m as { updateComponents?: { components: { id: string; children?: unknown }[] } })?.updateComponents;
    return Array.isArray(u?.components) && u.components.every((c) => c && typeof c === 'object')
      ? {
          ...m,
          updateComponents: {
            ...u,
            components: u.components
              .filter((c) => !drop.has(c.id))
              .map((c) =>
                c.id === 'root' && Array.isArray(c.children)
                  ? { ...c, children: c.children.filter((x) => !drop.has(x)) }
                  : c,
              ),
          },
        }
      : m;
  });
}

/** A component this window has not registered (a host card whose component the host left out) would draw as nothing:
 *  it is drawn as a line that says which component is missing instead, so the gap is seen and not silent. */
/** What a window says of a view too large to draw (surface-limits.ts), in place of it. */
export const TOO_LARGE = 'This view is too large to display. Select fewer fields or split it into smaller panels.';
export const MISSING = (component: string) =>
  `This card needs the component "${component}", which this window has not registered.`;
export function withKnown(surface: Surface, known: Set<string>, say: (component: string) => string = MISSING): Surface {
  return surface.map((m) => {
    const u = (m as { updateComponents?: { components: { id: string; component?: string }[] } })?.updateComponents;
    if (
      !Array.isArray(u?.components) ||
      !u.components.every((c) => c && typeof c === 'object') ||
      u.components.every((c) => !c.component || known.has(c.component))
    )
      return m;
    return {
      ...m,
      updateComponents: {
        ...u,
        components: u.components.map((c) =>
          !c.component || known.has(c.component)
            ? c
            : { id: c.id, component: 'Text', variant: 'caption', text: say(c.component) },
        ),
      },
    };
  });
}

/** How a view is drawn. sources: the schemes the host serves pictures from besides http(s), e.g. ['media:'], each
 *  lowercase and ending in ':' (never javascript: or data:; picture-sources.ts): the blocks draw a picture from them.
 *  onEvent: what the person does in it, as the window's events for the session (ui.event): its buttons' actions and its
 *  blocks' own, as the shell reports them. onAction: its buttons' actions alone, as A2UI gives them. */
type DrawOptions = {
  onAction?: (a: unknown) => void;
  onEvent?: (e: WindowEvent) => void;
  components?: UiComponent[];
  head?: boolean;
  missing?: (component: string) => string;
  tooLarge?: string;
  sources?: readonly string[];
};

/** Apply a complete view snapshot. Returns true when the component tree may have changed. */
export function updateSurface(host: HTMLElement, view: View, which: 'wide' | 'compact', o: DrawOptions): boolean {
  guardA2uiArrays();
  if (o.sources) setPictureSources(host, o.sources);
  const surface = view[which];
  if (!withinSurfaceLimits(surface)) {
    releaseSurface(host);
    framesLeaving(host);
    host.textContent = o.tooLarge ?? TOO_LARGE;
    return true;
  }
  const key = o.components ?? NONE;
  if (!catalogs.has(key)) catalogs.set(key, [uiCatalog(key), basicWith(key)]);
  if (!knownNames.has(key)) knownNames.set(key, new Set(catalogs.get(key)![0].components.keys()));
  const messages = withKnown(o.head === false ? withoutHead(surface) : surface, knownNames.get(key)!, o.missing);
  const onEvent = o.onEvent;
  if (onEvent) routeBlockActions(host, view.name, onEvent);
  const onAction = onEvent
    ? (a: unknown) => {
        o.onAction?.(a);
        onEvent(actionEvent(view.name, a));
      }
    : o.onAction;
  return renderSnapshot(host, view.name, messages, catalogs.get(key)!, onAction);
}

/** Draw one of a view's surfaces in an element, or draw it again there as it is now (only what changed is drawn).
 *  Returns what takes it away: the surface drawn, and the routing of its events. */
export function drawSurface(host: HTMLElement, view: View, which: 'wide' | 'compact', o: DrawOptions = {}): () => void {
  updateSurface(host, view, which, o);
  return () => {
    stopBlockActions(host);
    releaseSurface(host);
    framesLeaving(host); // its MCP Apps hear it before their frames go
    host.querySelector(':scope > a2ui-surface')?.remove();
  };
}

/** Draw a view in the layout the host's width fits. A2UI has no breakpoints, so both surfaces are kept and switched.
 *  theme: dress it in ui's theme (the shell always is). */
export function mountView(
  host: HTMLElement,
  view: View,
  o: {
    onAction?: (a: unknown) => void;
    onEvent?: (e: WindowEvent) => void;
    tokens?: ShellSkin;
    components?: UiComponent[];
    compactBelow?: number;
    theme?: boolean;
    metrics?: ViewMetrics;
    missing?: (component: string) => string;
    sources?: readonly string[];
  } = {},
): () => void {
  setPictureSources(host, o.sources); // checked before anything is drawn
  let current: 'wide' | 'compact' | null = null;
  const addedTheme = o.theme && !host.classList.contains('ui-theme');
  if (o.theme) {
    useTheme(rootOf(host));
    host.classList.add('ui-theme');
  }
  const skin = o.tokens ? skinFor(host, o.tokens) : undefined; // the host's tokens, on this view alone
  const resetMetrics = o.metrics && setMetrics(host, o.metrics);
  if (o.metrics && host.dataset.uiMetrics) useMetricStyles(rootOf(host));
  const draw = () => {
    const want = host.clientWidth < (o.compactBelow ?? 600) ? 'compact' : 'wide';
    if (want === current) return;
    current = want;
    drawSurface(host, view, want, o);
  };
  draw();
  // a resize switches the surface in the next frame, once: never inside the observer's own delivery, where a surface of
  // another height (a table drawn compact as a list) would resize the host again
  const win = host.ownerDocument.defaultView ?? window;
  let pending = 0;
  const watch = new ResizeObserver(() => {
    if (!pending)
      pending = win.requestAnimationFrame(() => {
        pending = 0;
        draw();
      });
  });
  watch.observe(host);
  return () => {
    watch.disconnect();
    win.cancelAnimationFrame(pending);
    stopBlockActions(host);
    releaseSurface(host);
    resetMetrics?.();
    setPictureSources(host); // the next view drawn here names its own
    if (addedTheme) host.classList.remove('ui-theme');
    skin?.();
  };
}
let skins = 0;
/** A host's tokens on one element: a style of its own where the element is drawn, beating the theme's. Returns what
 *  takes them away. */
function skinFor(host: HTMLElement, tokens: ShellSkin): () => void {
  const id = `v${++skins}`,
    root = rootOf(host);
  host.dataset.uiSkin = id;
  const style = host.ownerDocument.createElement('style');
  style.textContent = skinCss(`.ui-theme[data-ui-skin="${id}"]`, tokens);
  ('head' in root ? root.head : root).append(style);
  return () => {
    style.remove();
    delete host.dataset.uiSkin;
  };
}

/** An element A2UI drew, with its component's id and, in a list, its row's data path; or a part of a card's own
 *  component, marked with the same (data-ui-part, data-ui-path). */
type Drawn = HTMLElement & { context?: { componentModel?: { id?: string }; dataContext?: { path?: string } } };
const idOf = (e: Drawn) => e.context?.componentModel?.id ?? e.dataset?.uiPart;
const pathOf = (e: Drawn) => e.context?.dataContext?.path ?? e.dataset?.uiPath;

/** Read back what a surface drew: for each probe, the text of its component (in a list, at its row's data path) and
 *  whether it is in sight in the pane; for a frame, its size and whether it has loaded (the shell marks frames that
 *  have, data-loaded). null where nothing was found: in a tab that is not open, A2UI draws nothing. Read from A2UI's own
 *  elements, never from pixels. The elements are walked once, into the probes' components in document order. */
export function readBack(
  body: HTMLElement,
  probes: readonly Pick<Probe, 'component' | 'path' | 'frame'>[],
): ReadBack[] {
  const wanted = new Set(probes.map((p) => p.component));
  const drawn = new Map<string, Drawn[]>();
  for (const element of body.querySelectorAll<Drawn>('*')) {
    const id = idOf(element);
    if (id === undefined || !wanted.has(id)) continue;
    const same = drawn.get(id);
    if (same) same.push(element);
    else drawn.set(id, [element]);
  }
  const box = body.getBoundingClientRect();
  const seen = (r: DOMRect) =>
    r.width > 0 && r.height > 0 && r.bottom > box.top && r.top < box.bottom && r.right > box.left && r.left < box.right;
  return probes.map((p, i) => {
    const same = drawn.get(p.component) ?? [];
    const el = same.find((e) => !p.path || pathOf(e) === p.path) ?? same[0];
    if (!el) return { i, text: null, visible: false };
    if (p.frame) {
      const f = el.querySelector('iframe');
      if (!f) return { i, text: null, visible: false };
      const r = f.getBoundingClientRect();
      return {
        i,
        text: null,
        visible: seen(r),
        frame: { w: Math.round(r.width), h: Math.round(r.height), loaded: f.dataset.loaded === '1' },
      };
    }
    const range = el.ownerDocument.createRange();
    range.selectNodeContents(el); // the text's own box: A2UI's elements may lay out as their contents
    return {
      i,
      text: (el.textContent ?? '').replace(/\s+/g, ' ').trim(),
      visible: seen(range.getBoundingClientRect()),
    };
  });
}

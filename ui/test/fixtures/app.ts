// A host's window, as the browser tests load it (bundled to app.bundle.js): the renderer's surfaces in #surfaces, with
// a catalog of the host's own beside A2UI's basic one, and the display bridge of the MCP Apps frames in #apps. What
// the window sends back, and what the apps ask of the host, are kept on window.app for the tests to read.
import { nothing } from 'lit';
import { A2uiLitElement, basicCatalog, type LitComponentApi } from '@a2ui/lit/v0_9';
import { DynamicStringSchema } from '@a2ui/web_core/v0_9';
import { ColumnApi } from '@a2ui/web_core/v0_9/basic_catalog';
import {
  connectAppFrames,
  html,
  mountSurface,
  type AppFrameMessage,
  type MountedSurfaces,
} from '../../src/renderer/index.js';
import { checkClientMessage, type A2uiClientMessage } from '../../src/index.js';

/** The host's own catalog: the basic catalog's components, and a Badge of its own. */
export const HOST_CATALOG = 'urn:test:host-catalog';
const badge = {
  name: 'Badge',
  schema: ColumnApi.schema
    .pick({ weight: true, accessibility: true })
    .extend({ label: DynamicStringSchema.optional() }),
};
class Badge extends A2uiLitElement<typeof badge, { label?: string }> {
  static tagName = 'test-badge';
  override createRenderRoot() {
    return this;
  }
  override render() {
    return this.controller ? html`<b class="badge">${this.controller.props.label ?? ''}</b>` : nothing;
  }
}
const hostCatalog = basicCatalog.derive({
  catalogId: HOST_CATALOG,
  components: [
    ...basicCatalog.components.keys(),
    { ...badge, tagName: Badge.tagName, element: Badge } satisfies LitComponentApi,
  ],
});

let surfaces: MountedSurfaces | undefined;
let bridge: ReturnType<typeof connectAppFrames> | undefined;
let listening: ((event: MessageEvent) => void) | undefined;
const said: A2uiClientMessage[] = [];
const asked: AppFrameMessage[] = [];

const app = {
  said,
  asked,
  /** Mount the surfaces, with the host's catalog or with A2UI's basic one alone. */
  mount(withHostCatalog = true) {
    surfaces?.destroy();
    said.length = 0;
    const host = document.querySelector<HTMLElement>('#surfaces')!;
    surfaces = mountSurface(host, {
      ...(withHostCatalog ? { catalogs: [hostCatalog] } : {}),
      onMessage: (message) => said.push(message),
    });
  },
  apply: (messages: unknown) => surfaces!.apply(messages),
  capabilities: () => surfaces!.capabilities(),
  surfaceIds: () => surfaces!.surfaceIds(),
  destroy: () => surfaces?.destroy(),
  /** Whether each message the window sent back is one A2UI takes. */
  checked: () => said.map((m) => checkClientMessage(m).ok),
  /** Connect the frames in #apps, in the window's language or the browser's. */
  frames(locale?: string, styles?: Record<string, string>) {
    const root = document.querySelector<HTMLElement>('#apps')!;
    asked.length = 0;
    bridge = connectAppFrames(root, (message) => asked.push(message), {
      ...(locale ? { locale } : {}),
      ...(styles ? { styles } : {}),
    });
    if (listening) window.removeEventListener('message', listening);
    listening = (event) => bridge?.receive(event);
    window.addEventListener('message', listening);
  },
  send: (frame: string, mount: string, message: unknown) => bridge!.send(frame, mount, message),
  setLocale: (tag?: string) => bridge!.setLocale(tag),
  setStyles: (variables: Record<string, string>) => bridge!.setStyles(variables),
  themeChanged: () => bridge!.themeChanged(),
  /** Ask the apps in an element to tear down: whether there were any, once each answered or its wait is over. */
  async tearDown(selector: string) {
    const waiting = bridge!.tearDown(document.querySelector(selector)!);
    if (!waiting) return false;
    await waiting;
    return true;
  },
  disconnect() {
    bridge?.destroy();
    if (listening) window.removeEventListener('message', listening);
    listening = undefined;
  },
};
export type FixtureApp = typeof app;
window.app = app;

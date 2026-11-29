// A2UI surfaces in a host's element, drawn by A2UI's own Lit renderer: A2UI's basic catalog, after the catalogs the host
// registers the A2UI way (a catalog of its own components, under its own id). The messages are an agent's, exactly as
// A2UI defines them; what comes back is A2UI's too: the person's actions, and the errors of what could not be drawn,
// as client-to-server messages. Nothing here draws anything of its own. Runs in a browser (an Electron window, a web app).
import { MessageProcessor, type ActionPayload, type Catalog } from '@a2ui/web_core/v0_9';
import { basicCatalog, type A2uiSurface, type LitComponentApi } from '@a2ui/lit/v0_9';
import { A2UI_VERSION, BASIC_CATALOG } from '../catalog-id.js';
import type { A2uiClientMessage } from '../a2ui-check.js';
import { jsonLength, MAX_BATCH_CHARS } from '../a2ui-check.js';
import { surfaceIdOf, type A2uiMessage } from '../surface-stream.js';
import { withinSurfaceLimits } from '../surface-limits.js';
import { guardA2uiArrays } from './a2ui-limits.js';
import { framesLeaving } from './frames.js';

export type MountOptions = {
  /** The host's own catalogs, registered the A2UI way; A2UI's basic catalog comes after them. */
  catalogs?: readonly Catalog<LitComponentApi>[];
  /** What the window sends back, as A2UI defines it: the person's actions, and errors of what could not be drawn. */
  onMessage?: (message: A2uiClientMessage) => void;
};
export type MountedSurfaces = {
  /** Apply an agent's messages: the errors of those that could not be applied, as A2UI client messages (each also
   *  goes to onMessage). A batch over the limits is refused whole, before A2UI parses it. */
  apply(messages: unknown): A2uiClientMessage[];
  /** What this window draws, as A2UI's client capabilities say it: the catalogs it has, by id. */
  capabilities(): { 'v0.9': { supportedCatalogIds: string[] } };
  /** The surfaces drawn, in the order they were made. */
  surfaceIds(): string[];
  /** Take every surface away, and stop. */
  destroy(): void;
};

/** A2UI's action as its client-to-server message. */
const actionMessage = (a: ActionPayload): A2uiClientMessage => ({
  version: A2UI_VERSION,
  action: {
    name: a.name,
    surfaceId: a.surfaceId,
    sourceComponentId: a.sourceComponentId,
    timestamp: a.timestamp,
    context: a.context,
  },
});

/** Draw the surfaces an agent's A2UI messages make, each in an a2ui-surface element of its own in host, in the order
 *  they are made (data-surface-id, its id). */
export function mountSurface(host: HTMLElement, options: MountOptions = {}): MountedSurfaces {
  guardA2uiArrays();
  const catalogs = [...(options.catalogs ?? []), basicCatalog];
  const tell = (message: A2uiClientMessage) => options.onMessage?.(message);
  let stopped = false;
  const processor = new MessageProcessor<LitComponentApi>(catalogs, (action) => {
    if (!stopped) tell(actionMessage(action));
  });
  const drawn = new Map<string, A2uiSurface>();
  const made = processor.onSurfaceCreated((surface) => {
    const element = host.ownerDocument.createElement('a2ui-surface') as A2uiSurface;
    element.dataset.surfaceId = surface.id;
    element.surface = surface;
    host.append(element);
    drawn.set(surface.id, element);
  });
  const gone = processor.onSurfaceDeleted((id) => {
    const element = drawn.get(id);
    drawn.delete(id);
    if (!element) return;
    framesLeaving(element); // its MCP Apps hear it before their frames go
    element.remove();
  });
  return {
    apply(messages) {
      if (stopped) throw new Error('These surfaces were taken away');
      const list = (Array.isArray(messages) ? messages : [messages]) as A2uiMessage[];
      if (jsonLength(list) > MAX_BATCH_CHARS || !withinSurfaceLimits(list)) {
        const refused: A2uiClientMessage = {
          version: A2UI_VERSION,
          error: {
            code: 'TOO_LARGE',
            surfaceId: (list[0] && surfaceIdOf(list[0])) ?? '',
            message: 'The messages exceed the rendering limits; send fewer, or a smaller surface.',
          },
        };
        tell(refused);
        return [refused];
      }
      const errors = processor
        .processMessagesWithErrors(structuredClone(list))
        .map((e): A2uiClientMessage => ({ version: e.version, error: { ...e.error } }));
      for (const e of errors) tell(e);
      return errors;
    },
    capabilities: () => ({
      'v0.9': { supportedCatalogIds: [...new Set(catalogs.map((c) => c.id))] },
    }),
    surfaceIds: () => [...drawn.keys()],
    destroy() {
      if (stopped) return;
      stopped = true;
      made.unsubscribe();
      gone.unsubscribe();
      for (const element of drawn.values()) {
        framesLeaving(element);
        element.remove();
      }
      drawn.clear();
      processor.dispose();
    },
  };
}

export { BASIC_CATALOG };

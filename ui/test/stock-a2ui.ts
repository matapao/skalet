// A stock A2UI processor, as any window that renders A2UI has one, for checking messages against A2UI itself.
import { MessageProcessor, STRICT_VALIDATION } from '@a2ui/web_core/v0_9';
import { basicCatalog, ColumnApi } from '@a2ui/web_core/v0_9/basic_catalog';
import type { SurfaceState } from '../src/surface-stream.js';

/** A catalog of a host's own, by id, as a host registers one the A2UI way. */
export const HOST_CATALOG = 'urn:test:host-catalog';

/** A stock A2UI processor that validates strictly, with the basic catalog and, under a host's catalog id, each other
 *  component named, taking any props (what each takes is its own test's). */
export function stockProcessor(names: Iterable<string>) {
  const common = ColumnApi.schema.pick({ weight: true, accessibility: true }).passthrough();
  // a placeholder element for each: this processor only validates and keeps state, and draws nothing
  const own = [...new Set(names)]
    .filter((n) => !basicCatalog.components.has(n))
    .map((name) => ({
      name,
      schema: common,
      tagName: `x-${name.toLowerCase()}`,
      element: class {} as unknown as CustomElementConstructor,
    }));
  const uiKit = basicCatalog.derive({
    catalogId: HOST_CATALOG,
    components: [...basicCatalog.components.keys(), ...own],
  });
  return new MessageProcessor([uiKit, basicCatalog], undefined, { validationConfig: STRICT_VALIDATION });
}
/** A state with its components by id: the order they came in says nothing to A2UI. */
export const byId = (s: SurfaceState | undefined) =>
  s && { ...s, components: Object.fromEntries(s.components.map((c) => [c.id, c])) };
/** What a processor holds of a surface, in the shape of a state, to compare with one. */
/** A surface as the stock processor's model holds it: its components, and its data model. */
type Held = {
  componentsModel: { values: Iterable<{ id: string; type: string; properties: Record<string, unknown> }> };
  dataModel: { get(path: string): unknown };
};
export function heldOf(
  processor: MessageProcessor,
  surfaceId: string,
): { components: Record<string, unknown>; data: unknown } | undefined {
  const s = processor.model.getSurface(surfaceId) as unknown as Held | undefined;
  if (!s) return undefined;
  const components = Object.fromEntries(
    [...s.componentsModel.values].map((c) => [c.id, { id: c.id, component: c.type, ...c.properties }]),
  );
  return { components, data: s.dataModel.get('/') };
}

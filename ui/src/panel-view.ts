// One panel of a view as a view of its own: its card, everything in it, and the data it reads, under a root of its own,
// so a window draws any panel where it wants (drawSurface), apart from the rest of its view. Its events still name its
// view. Shared by the server and the window, so nothing else here.
import { componentsOf, dataModelOf, surfaceOf } from './catalog-id.js';
import { pidFor } from './panel-id.js';

type Message = Record<string, unknown>;
type ViewLike = {
  name: string;
  wide: Message[];
  compact: Message[];
  probes?: { wide: { panel: string }[]; compact: { panel: string }[] };
};

/** The ids a component holds: its child, its children (or its list's item), and each of its tabs' child. */
function heldBy(c: Message): string[] {
  const out: string[] = [];
  if (typeof c.child === 'string') out.push(c.child);
  if (Array.isArray(c.children)) out.push(...c.children.filter((k): k is string => typeof k === 'string'));
  else if (c.children && typeof c.children === 'object') {
    const item = (c.children as { componentId?: unknown }).componentId;
    if (typeof item === 'string') out.push(item);
  }
  if (Array.isArray(c.tabs))
    for (const t of c.tabs as { child?: unknown }[]) if (typeof t?.child === 'string') out.push(t.child);
  return out;
}

/** One panel's part of a surface: its card and all it holds, under a root of their own, and the data the panel reads;
 *  without its title where title is false (a host that heads it itself). Undefined where the surface has no such panel. */
export function panelSurface(surface: Message[], panel: string, o: { title?: boolean } = {}): Message[] | undefined {
  const created = surface[0]?.createSurface as { surfaceId?: string; catalogId?: string } | undefined;
  const components = componentsOf(surface);
  const pid = pidFor(panel);
  if (!created?.surfaceId || !created.catalogId || !components?.some((c) => c.id === pid)) return undefined;
  const byId = new Map(components.map((c) => [c.id as string, c]));
  const leftOut = o.title === false ? new Set([`${pid}__title`]) : new Set<string>();
  const kept: Message[] = [],
    seen = new Set<string>();
  const keep = (id: string) => {
    const c = byId.get(id);
    if (!c || seen.has(id) || leftOut.has(id)) return;
    seen.add(id);
    const held = heldBy(c);
    kept.push(
      Array.isArray(c.children) && held.some((h) => leftOut.has(h))
        ? { ...c, children: (c.children as string[]).filter((h) => !leftOut.has(h)) }
        : c,
    );
    held.forEach(keep);
  };
  keep(pid);
  const model = (dataModelOf(surface)?.panels as Record<string, unknown> | undefined)?.[pid];
  const root = { id: 'root', component: 'Column', children: [pid] };
  return surfaceOf(created.surfaceId, created.catalogId, [root, ...kept], {
    panels: model === undefined ? {} : { [pid]: model },
  });
}

/** One panel of a view as a view of its own, under the view's name: each of its surfaces cut to the panel, and what to
 *  read back of it. Undefined where the view has no such panel. */
export function panelView<V extends ViewLike>(view: V, panel: string, o: { title?: boolean } = {}): V | undefined {
  const wide = panelSurface(view.wide, panel, o),
    compact = panelSurface(view.compact, panel, o);
  if (!wide || !compact) return undefined;
  const probes = view.probes && {
    wide: view.probes.wide.filter((p) => p.panel === panel),
    compact: view.probes.compact.filter((p) => p.panel === panel),
  };
  return { ...view, wide, compact, ...(probes ? { probes } : {}) };
}

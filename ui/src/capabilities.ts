// What a window can draw, as it says when a session opens (open's renderer): the A2UI version it reads, the catalogs
// it has, and the components it draws of the UI's catalog, its own among them. Each view is compiled to that: a built-in
// card as one named component where the window has it, which a host may draw its own way (drawKind), and as the basic
// catalog's parts where it has not, which any A2UI window draws. Shared by the server and the window.
import { BASIC_CATALOG, UI_CATALOG } from './catalog-id.js';

/** What a window can draw. */
export type RendererCapabilities = { a2ui?: 'v0.9'; catalogs?: string[]; components?: string[] };
/** The component each built-in card is drawn as, by a window that has it. */
export const KIND_COMPONENTS = {
  kpi: 'VKpi',
  table: 'VTable',
  list: 'VList',
  timeline: 'VTimeline',
  record: 'VRecord',
  text: 'VText',
} as const;
export type KindName = keyof typeof KIND_COMPONENTS;
/** A window that draws A2UI's basic catalog alone: what each view is compiled for when the window says nothing. */
export const BASIC_RENDERER: RendererCapabilities = { a2ui: 'v0.9', catalogs: [BASIC_CATALOG] };

/** The built-in cards' components a window draws: those it names, where it has the UI's catalog. */
export function namedKinds(c?: RendererCapabilities): ReadonlySet<string> {
  if (!c?.catalogs?.includes(UI_CATALOG)) return new Set();
  const has = new Set(c.components ?? []);
  return new Set(Object.values(KIND_COMPONENTS).filter((name) => has.has(name)));
}
/** Capabilities as a host gives them, checked: what is not one is refused with why (a TypeError). */
export function capabilitiesGiven(c: unknown): RendererCapabilities | undefined {
  if (c === undefined) return undefined;
  const o = c as Record<string, unknown>;
  const strings = (v: unknown) => v === undefined || (Array.isArray(v) && v.every((x) => typeof x === 'string'));
  if (
    !c ||
    typeof c !== 'object' ||
    (o.a2ui !== undefined && o.a2ui !== 'v0.9') ||
    !strings(o.catalogs) ||
    !strings(o.components)
  )
    throw new TypeError(
      'renderer: { a2ui?: "v0.9", catalogs?: string[], components?: string[] }, as capabilitiesOf gives it in the window',
    );
  const list = (v: unknown) => [...(v as string[])]; // a copy: what the host holds may change, what was said stays
  return {
    ...(o.a2ui ? { a2ui: 'v0.9' as const } : {}),
    ...(o.catalogs ? { catalogs: list(o.catalogs) } : {}),
    ...(o.components ? { components: list(o.components) } : {}),
  };
}

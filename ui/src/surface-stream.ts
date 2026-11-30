// A surface as a stream of A2UI messages: what changed between two of its states, and a state from the messages that
// made it, as A2UI applies them. A session keeps each surface the agent made, so a window that opens late, or loses
// what it held, is sent the whole of it again. Shared by the server and the renderer, so nothing else here (no Node
// built-ins).
import { A2UI_VERSION, componentsOf, dataModelOf, surfaceOf } from './catalog-id.js';

/** One A2UI message, as JSON. */
export type A2uiMessage = Record<string, unknown>;
/** A surface as a window holds it: its id, its catalog, its components and the data they read; and what else its
 *  creation said (A2UI's theme and sendDataModel), kept as it was sent. */
export type SurfaceState = {
  surfaceId: string;
  catalogId: string;
  components: A2uiMessage[];
  data?: Record<string, unknown>;
  created?: A2uiMessage;
};
/** A write to a data model: the value at a JSON Pointer, or no value to remove it. */
type Write = { path: string; value?: unknown };

/** More writes than this below one place are sent as one write of all of it. */
const MOST_WRITES = 64;

const isRecord = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
const step = (key: string | number) => `/${String(key).replace(/~/g, '~0').replace(/\//g, '~1')}`;
const unstep = (segment: string) => segment.replace(/~1/g, '/').replace(/~0/g, '~');

/** The segments a data model's path may not name: JavaScript reads them as an object's prototype, so a write through
 *  one would change every object of the process that applies it. */
const UNSAFE = new Set(['__proto__', 'constructor', 'prototype']);

/** Whether a data model's path (a JSON Pointer) names a segment no write may go through. */
export function unsafePath(path: string): boolean {
  return path
    .split('/')
    .slice(1)
    .map(unstep)
    .some((segment) => UNSAFE.has(segment));
}

/** Whether two JSON values are the same, key order aside. */
export function sameJson(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (Array.isArray(a) || Array.isArray(b)) {
    if (!Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) return false;
    return a.every((x, i) => sameJson(x, b[i]));
  }
  if (!isRecord(a) || !isRecord(b)) return false;
  const keys = Object.keys(a);
  if (keys.length !== Object.keys(b).length) return false;
  return keys.every((k) => Object.hasOwn(b, k) && sameJson(a[k], b[k]));
}

/** The state a whole surface sets: its creation, its components and the data at its root; undefined for messages that
 *  do not begin by creating a surface. */
export function stateOf(surface: readonly A2uiMessage[]): SurfaceState | undefined {
  const created = surface[0]?.createSurface as { surfaceId?: unknown; catalogId?: unknown } | undefined;
  if (typeof created?.surfaceId !== 'string' || typeof created.catalogId !== 'string') return undefined;
  const data = dataModelOf(surface);
  const more = creationOf(created);
  return {
    surfaceId: created.surfaceId,
    catalogId: created.catalogId,
    components: componentsOf(surface) ?? [],
    ...(data === undefined ? {} : { data }),
    ...(more ? { created: more } : {}),
  };
}

/** What a creation says besides its surface and catalog (A2UI's theme, sendDataModel), or undefined for nothing. */
function creationOf(created: A2uiMessage): A2uiMessage | undefined {
  const more: A2uiMessage = { ...created };
  delete more.surfaceId;
  delete more.catalogId;
  return Object.keys(more).length ? structuredClone(more) : undefined;
}

/** The messages that make a state from nothing. */
export const messagesOf = (s: SurfaceState): A2uiMessage[] => {
  const made =
    s.data === undefined
      ? surfaceOf(s.surfaceId, s.catalogId, s.components)
      : surfaceOf(s.surfaceId, s.catalogId, s.components, s.data);
  if (s.created) made[0] = { ...made[0], createSurface: { ...made[0].createSurface, ...s.created } };
  return made;
};

/** The message that deletes a surface. A2UI deletes only a surface the window was sent. */
export const surfaceGone = (surfaceId: string): A2uiMessage[] => [
  { version: A2UI_VERSION, deleteSurface: { surfaceId } },
];

/** The writes that turn one data model into the next, at the deepest places that changed. A value that becomes null, or
 *  a list that shrinks, is written with what holds it, since A2UI removes a value written as null and keeps a list's
 *  length; more than MOST_WRITES writes below one place are one write of all of it. */
export function dataWrites(before: unknown, next: unknown, at = ''): Write[] {
  if (sameJson(before, next)) return [];
  const whole = [{ path: at || '/', value: next }];
  let out: Write[] = [];
  if (isRecord(before) && isRecord(next)) {
    for (const key of Object.keys(before)) if (!Object.hasOwn(next, key)) out.push({ path: `${at}${step(key)}` });
    for (const [key, value] of Object.entries(next)) {
      if (sameJson(before[key], value)) continue;
      if (value === null) return whole;
      out = out.concat(dataWrites(before[key], value, `${at}${step(key)}`));
    }
  } else if (Array.isArray(before) && Array.isArray(next) && next.length >= before.length) {
    for (const [i, value] of next.entries()) {
      if (sameJson(before[i], value)) continue;
      if (value === null) return whole;
      out = out.concat(dataWrites(before[i], value, `${at}${step(i)}`));
    }
  } else return whole;
  return out.length > MOST_WRITES ? whole : out;
}

/** The messages that turn one state of a surface into the next: none when nothing changed; else the components that
 *  changed or were added, then the data at the places that changed. A surface that drops a component or changes its
 *  catalog is deleted and made again, since A2UI deletes no component of a surface. */
export function surfaceDelta(before: SurfaceState | undefined, next: SurfaceState): A2uiMessage[] {
  if (!before) return messagesOf(next);
  if (before.surfaceId !== next.surfaceId)
    throw new Error(`surfaceDelta: ${before.surfaceId} is not ${next.surfaceId}`);
  const ids = new Set(next.components.map((c) => c.id));
  if (
    before.catalogId !== next.catalogId ||
    !sameJson(before.created, next.created) ||
    before.components.some((c) => !ids.has(c.id))
  )
    return [...surfaceGone(next.surfaceId), ...messagesOf(next)];
  const had = new Map(before.components.map((c) => [c.id, c]));
  const changed = next.components.filter((c) => !sameJson(had.get(c.id), c));
  const surfaceId = next.surfaceId;
  return [
    ...(changed.length ? [{ version: A2UI_VERSION, updateComponents: { surfaceId, components: changed } }] : []),
    ...dataWrites(before.data ?? {}, next.data ?? {}).map((w) => ({
      version: A2UI_VERSION,
      updateDataModel: { surfaceId, ...w },
    })),
  ];
}

/** A data model with one write applied, as A2UI applies it: no value (or null) removes, a list keeps its length. */
function written(data: Record<string, unknown> | undefined, w: Write): Record<string, unknown> {
  const segments = w.path === '/' || w.path === '' ? [] : w.path.slice(1).split('/').map(unstep);
  if (!segments.length) return isRecord(w.value) ? structuredClone(w.value) : {};
  // checkMessages refuses these first; here as well, so no caller can write through a prototype
  if (segments.some((segment) => UNSAFE.has(segment))) throw new Error(`no write goes through ${w.path}`);
  const root = structuredClone(data ?? {});
  let at: Record<string, unknown> | unknown[] = root;
  for (const [i, segment] of segments.slice(0, -1).entries()) {
    // only what the model holds of its own: never a value inherited from a prototype
    let held: unknown;
    if (Object.hasOwn(at, segment)) held = Array.isArray(at) ? at[Number(segment)] : at[segment];
    let made = held as Record<string, unknown> | unknown[];
    if (held === null || typeof held !== 'object') made = /^\d+$/.test(segments[i + 1]) ? [] : {}; // a container, as A2UI makes it
    if (Array.isArray(at)) at[Number(segment)] = made;
    else at[segment] = made;
    at = made;
  }
  const last = segments.at(-1)!,
    removes = w.value === undefined || w.value === null;
  if (Array.isArray(at)) {
    const i = Number(last);
    if (!removes) at[i] = structuredClone(w.value);
    else if (i < at.length) at[i] = undefined;
  } else if (removes) delete at[last];
  else at[last] = structuredClone(w.value);
  return root;
}

/** A surface's state after messages, as a window applies them; undefined once it is deleted. Messages for other
 *  surfaces are left out: the surface is the state's, or the one given, or else the first the messages create. */
export function applyMessages(
  state: SurfaceState | undefined,
  messages: readonly A2uiMessage[],
  surfaceId = state?.surfaceId,
): SurfaceState | undefined {
  let s = state,
    id = surfaceId;
  for (const m of messages) {
    const made = m.createSurface as { surfaceId: string; catalogId: string } | undefined;
    if (made) {
      id ??= made.surfaceId;
      const more = creationOf(made);
      if (made.surfaceId === id)
        s = {
          surfaceId: made.surfaceId,
          catalogId: made.catalogId,
          components: [],
          ...(more ? { created: more } : {}),
        };
      continue;
    }
    const gone = m.deleteSurface as { surfaceId: string } | undefined;
    if (gone) {
      if (gone.surfaceId === id) s = undefined;
      continue;
    }
    const update = m.updateComponents as { surfaceId: string; components: A2uiMessage[] } | undefined;
    if (update && s && update.surfaceId === id) {
      const components = [...s.components],
        at = new Map(components.map((c, i) => [c.id, i]));
      for (const c of update.components) {
        const i = at.get(c.id);
        if (i === undefined) {
          at.set(c.id, components.length);
          components.push(structuredClone(c));
        } else components[i] = structuredClone({ component: components[i].component, ...c });
      }
      s = { ...s, components };
      continue;
    }
    const data = m.updateDataModel as { surfaceId: string; path?: string; value?: unknown } | undefined;
    if (data && s && data.surfaceId === id)
      s = {
        ...s,
        data: written(s.data, {
          path: data.path ?? '/',
          ...(Object.hasOwn(data, 'value') ? { value: data.value } : {}),
        }),
      };
  }
  return s;
}

/** The surface each message is for, or undefined for a message that names none. */
export function surfaceIdOf(m: A2uiMessage): string | undefined {
  for (const key of ['createSurface', 'updateComponents', 'updateDataModel', 'deleteSurface']) {
    const body = m[key] as { surfaceId?: unknown } | undefined;
    if (typeof body?.surfaceId === 'string') return body.surfaceId;
  }
  return undefined;
}

/** Every surface after messages for any of them, as a window applies them: a surface deleted is gone from the map. */
export function surfacesAfter(
  surfaces: ReadonlyMap<string, SurfaceState>,
  messages: readonly A2uiMessage[],
): Map<string, SurfaceState> {
  const next = new Map(surfaces);
  for (const m of messages) {
    const id = surfaceIdOf(m);
    if (id === undefined) continue;
    const after = applyMessages(next.get(id), [m], id);
    if (after) next.set(id, after);
    else next.delete(id);
  }
  return next;
}

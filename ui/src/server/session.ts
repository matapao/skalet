// One session's A2UI: the surfaces its agent made, as a window holds them (surface-stream.ts), and the window's messages
// back (the person's actions, its errors), queued for the agent. What is sent is checked whole before any of it is
// applied: A2UI's own schema and the limits, a catalog the window draws, a surface made once and only then updated or
// deleted. The host sends too (surfaces it restores, data it fills), and each change says which of them sent it; the
// data model's places the host keeps (hostPaths) are the host's to write, and the agent's to read. The data model, the
// flow and what the surfaces say are the agent's and its app's.
import {
  checkClientMessage,
  checkMessages,
  clientSurfaceOf,
  jsonLength,
  type A2uiClientMessage,
  type Checked,
} from '../a2ui-check.js';
import { withinSurfaceLimits } from '../surface-limits.js';
import {
  messagesOf,
  pointerOf,
  surfaceIdOf,
  surfacesAfter,
  type A2uiMessage,
  type SurfaceState,
} from '../surface-stream.js';
import { MAX_QUEUED, MAX_SESSION_CHARS, MAX_SESSION_COMPONENTS, MAX_SURFACES, MAX_WAIT_MS } from './limits.js';

/** Who sent: the session's agent (a2ui_send), or the host itself (UiSession.send). Stamped here, never taken from
 *  what was sent. */
export type SentBy = 'agent' | 'host';
/** What changed in a session's surfaces with one send: who sent it, its messages exactly, each surface they left as it
 *  is now, and the surfaces they deleted. */
export type SurfaceChange = { from: SentBy; messages: A2uiMessage[]; surfaces: SurfaceState[]; gone: string[] };
/** A data-model place the agent may not write: the place itself, one inside it, or one holding it, which a write
 *  would replace whole ('/' holds every place). Compared by the segments the write goes through (pointerOf), so a check
 *  and a write never read one path as two places; a path that isn't a pointer is refused before this. */
function overlaps(path: readonly string[] | undefined, kept: readonly string[]): boolean {
  return !path || path.slice(0, kept.length).every((segment, i) => segment === kept[i]);
}

/** What a surface holds, as a window is sent it again: its components, and its length as JSON. */
type Size = { components: number; chars: number };
const sizeOf = (s: SurfaceState): Size => ({ components: s.components.length, chars: jsonLength(messagesOf(s)) });

/** What a read gives the agent: the window's messages since its last read, oldest first, and how many went unread
 *  past the queue's limit. */
export type ReadMessages = { messages: A2uiClientMessage[]; dropped: number };

export type SessionHooks = {
  /** Each send, once it is checked and applied (the agent's, and the host's unless it asked not to be told): the host
   *  passes the messages to its window. */
  onSurface?: (change: SurfaceChange) => void;
  /** Each message the window sends back, as it comes: for a host that puts it in the agent's turn itself. */
  onClientMessage?: (message: A2uiClientMessage) => void;
};

export class SurfaceSession {
  private surfaces = new Map<string, SurfaceState>();
  private queue: A2uiClientMessage[] = [];
  private dropped = 0;
  private waiting = new Set<() => void>();
  private closed = false;
  private readonly catalogIds: readonly string[];
  private readonly hooks: SessionHooks;
  private readonly hostPaths: readonly string[];
  private readonly kept: readonly (readonly string[])[];
  private sizes = new Map<string, Size>();

  constructor(catalogIds: readonly string[], hooks: SessionHooks, hostPaths: readonly string[] = []) {
    this.catalogIds = catalogIds;
    this.hooks = hooks;
    this.hostPaths = hostPaths;
    // startUi refuses a host path that isn't a pointer; one that got here anyway keeps the whole model
    this.kept = hostPaths.map((p) => pointerOf(p) ?? []);
  }

  /** Check messages and apply them, all or none: the surfaces there are after them, or why not. The agent's may not
   *  write a place the host keeps; the host's tell onSurface unless notify is false (a restore the window has had). */
  send(messages: unknown, from: SentBy = 'agent', notify = true): Checked<string[]> {
    if (this.closed) return { ok: false, errors: ['this session has closed'] };
    const checked = checkMessages(messages);
    if (!checked.ok) return checked;
    const errors: string[] = [];
    const there = new Set(this.surfaces.keys());
    for (const [i, m] of checked.value.entries()) {
      const id = surfaceIdOf(m) ?? '';
      const created = m.createSurface as { catalogId: string } | undefined;
      if (created) {
        if (there.has(id)) errors.push(`/${i}: the surface ${id} exists; update it, or delete it first`);
        else if (!this.catalogIds.includes(created.catalogId))
          errors.push(
            `/${i}: the window draws no catalog ${created.catalogId}; it draws ${this.catalogIds.join(', ')}`,
          );
        there.add(id);
      } else if (!there.has(id)) errors.push(`/${i}: no surface ${id}; create it first`);
      else if (m.deleteSurface) there.delete(id);
      const data = m.updateDataModel as { path?: string } | undefined;
      const path = data?.path ?? '/';
      if (data && from === 'agent' && this.kept.some((kept) => overlaps(pointerOf(path), kept)))
        errors.push(
          `/${i}: the data model at ${path} is the host's (it keeps ${this.hostPaths.join(', ')}): read it, and write elsewhere`,
        );
    }
    if (there.size > MAX_SURFACES)
      errors.push(`/: at most ${MAX_SURFACES} surfaces at once; delete those you are done with`);
    if (errors.length) return { ok: false, errors };
    const before = this.surfaces;
    // applied aside first, and kept only when every write went through and what the session holds stays bounded
    let after: Map<string, SurfaceState>;
    try {
      after = surfacesAfter(before, checked.value);
    } catch (error) {
      return { ok: false, errors: [`/: ${error instanceof Error ? error.message : String(error)}`] };
    }
    const touched = new Set(checked.value.map((m) => surfaceIdOf(m) ?? ''));
    const sizes = this.sizesAfter(after, touched);
    if (!sizes.ok) return sizes;
    this.surfaces = after;
    this.sizes = sizes.value;
    if (notify)
      this.hooks.onSurface?.({
        from,
        messages: checked.value,
        surfaces: [...touched].flatMap((id) => this.surfaces.get(id) ?? []),
        gone: [...touched].filter((id) => before.has(id) && !this.surfaces.has(id)),
      });
    return { ok: true, value: [...this.surfaces.keys()] };
  }

  /** Each surface's size after a send that touched some of them, or why the session can't hold them: a surface a window
   *  couldn't be sent again whole, or more components or JSON in all than the session's limits. */
  private sizesAfter(
    after: ReadonlyMap<string, SurfaceState>,
    touched: ReadonlySet<string>,
  ): Checked<Map<string, Size>> {
    const sizes = new Map<string, Size>();
    let components = 0,
      chars = 0;
    for (const [id, s] of after) {
      // a surface changed is walked within the limits first, so a long list is refused before it is measured
      if (touched.has(id) && !withinSurfaceLimits(messagesOf(s)))
        return { ok: false, errors: [`/: the surface ${id} would exceed the rendering limits; make it smaller`] };
      const size = (!touched.has(id) && this.sizes.get(id)) || sizeOf(s);
      sizes.set(id, size);
      components += size.components;
      chars += size.chars;
    }
    if (components > MAX_SESSION_COMPONENTS)
      return {
        ok: false,
        errors: [`/: at most ${MAX_SESSION_COMPONENTS} components in all of a session's surfaces; delete some first`],
      };
    if (chars > MAX_SESSION_CHARS)
      return {
        ok: false,
        errors: [
          `/: at most ${MAX_SESSION_CHARS} characters of JSON in all of a session's surfaces; delete some first`,
        ],
      };
    return { ok: true, value: sizes };
  }

  /** The surfaces as they are now. */
  states(): SurfaceState[] {
    return [...this.surfaces.values()].map((s) => structuredClone(s));
  }

  /** The messages that make every surface from nothing: for a window that opens late, or lost what it held. */
  snapshot(): A2uiMessage[] {
    return [...this.surfaces.values()].flatMap(messagesOf);
  }

  /** A message the window sends back, checked as A2UI reads it and about a surface of this session's; undefined when
   *  it is kept for the agent, else why not. */
  deliver(message: unknown): string | undefined {
    if (this.closed) return 'this session has closed';
    const checked = checkClientMessage(message);
    if (!checked.ok) return checked.errors.join('; ');
    const surface = clientSurfaceOf(checked.value);
    if (checked.value.action && (surface === undefined || !this.surfaces.has(surface)))
      return `no surface ${String(surface)} in this session`;
    this.queue.push(checked.value);
    while (this.queue.length > MAX_QUEUED) {
      this.queue.shift();
      this.dropped++;
    }
    this.hooks.onClientMessage?.(checked.value);
    for (const wake of this.waiting) wake();
    return undefined;
  }

  /** The window's messages since the last read, waiting up to waitMs (at most MAX_WAIT_MS) for the first. */
  async read(waitMs = 0): Promise<ReadMessages> {
    const wait = Math.min(Math.max(0, waitMs), MAX_WAIT_MS);
    if (!this.queue.length && wait > 0 && !this.closed)
      await new Promise<void>((resolve) => {
        const wake = () => {
          clearTimeout(timer);
          this.waiting.delete(wake);
          resolve();
        };
        const timer = setTimeout(wake, wait);
        this.waiting.add(wake);
      });
    const out = { messages: this.queue, dropped: this.dropped };
    this.queue = [];
    this.dropped = 0;
    return out;
  }

  /** No more sends or deliveries; a read waiting now returns what there is. */
  close() {
    this.closed = true;
    for (const wake of this.waiting) wake();
  }
}

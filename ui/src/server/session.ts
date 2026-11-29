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
  type A2uiClientMessage,
  type Checked,
} from '../a2ui-check.js';
import { messagesOf, surfaceIdOf, surfacesAfter, type A2uiMessage, type SurfaceState } from '../surface-stream.js';
import { MAX_QUEUED, MAX_SURFACES, MAX_WAIT_MS } from './limits.js';

/** Who sent: the session's agent (a2ui_send), or the host itself (UiSession.send). Stamped here, never taken from
 *  what was sent. */
export type SentBy = 'agent' | 'host';
/** What changed in a session's surfaces with one send: who sent it, its messages exactly, each surface they left as it
 *  is now, and the surfaces they deleted. */
export type SurfaceChange = { from: SentBy; messages: A2uiMessage[]; surfaces: SurfaceState[]; gone: string[] };
/** A data-model place the agent may not write: the place itself, one inside it, or one holding it, which a write
 *  would replace whole ('/' holds every place). JSON Pointers, compared as written. */
function overlaps(path: string, kept: string): boolean {
  return path === kept || path.startsWith(kept + '/') || path === '/' || kept.startsWith(path + '/');
}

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

  constructor(catalogIds: readonly string[], hooks: SessionHooks, hostPaths: readonly string[] = []) {
    this.catalogIds = catalogIds;
    this.hooks = hooks;
    this.hostPaths = hostPaths;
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
      if (data && from === 'agent' && this.hostPaths.some((kept) => overlaps(path, kept)))
        errors.push(
          `/${i}: the data model at ${path} is the host's (it keeps ${this.hostPaths.join(', ')}): read it, and write elsewhere`,
        );
    }
    if (there.size > MAX_SURFACES)
      errors.push(`/: at most ${MAX_SURFACES} surfaces at once; delete those you are done with`);
    if (errors.length) return { ok: false, errors };
    const before = this.surfaces;
    this.surfaces = surfacesAfter(before, checked.value);
    const touched = new Set(checked.value.map((m) => surfaceIdOf(m) ?? ''));
    if (notify)
      this.hooks.onSurface?.({
        from,
        messages: checked.value,
        surfaces: [...touched].flatMap((id) => this.surfaces.get(id) ?? []),
        gone: [...touched].filter((id) => before.has(id) && !this.surfaces.has(id)),
      });
    return { ok: true, value: [...this.surfaces.keys()] };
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

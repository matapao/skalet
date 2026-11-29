// The window's views as a stream of A2UI messages (surface-stream.ts), for a host that passes its window messages
// (onSurface) beside each showing's whole surfaces (onView): each showing as what changed since the one before, a view's
// two surfaces under ids of their own, and a view deleted once it leaves the window.
import type { ShellState } from '../shell.js';
import type { Ask } from '../operations.js';
import type { Probe } from '../window-reports.js';
import {
  compactSurfaceId,
  messagesOf,
  renamed,
  stateOf,
  surfaceDelta,
  surfaceGone,
  type SurfaceState,
  type SurfaceUpdate,
} from '../surface-stream.js';
import type { Shown } from './contracts.js';

/** A view's update in a stream, with what the UI's window reads back. */
export type ViewUpdate = SurfaceUpdate<Probe, Ask>;
type Sent = {
  rev: number;
  wide: SurfaceState;
  compact: SurfaceState;
  also: Pick<ViewUpdate, 'seq' | 'probes' | 'ask'>;
};

const alsoOf = (v: Shown): Sent['also'] => ({
  ...(v.seq === undefined ? {} : { seq: v.seq }),
  ...(v.probes ? { probes: v.probes } : {}),
  ...(v.ask ? { ask: v.ask } : {}),
});

/** What a session sends a host's onSurface, and what it keeps of each view to send only what changed. */
export function surfaceSender(send: (u: ViewUpdate) => void) {
  const views = new Map<string, Sent>();
  let placed = new Set<string>();
  const whole = (view: string, s: Sent, reset?: true): ViewUpdate => ({
    view,
    rev: s.rev,
    wide: messagesOf(s.wide),
    compact: messagesOf(s.compact),
    ...s.also,
    ...(reset ? { reset } : {}),
  });
  const gone = (view: string) => {
    const was = views.get(view);
    if (!was) return;
    views.delete(view);
    send({ view, rev: was.rev + 1, wide: surfaceGone(view), compact: surfaceGone(compactSurfaceId(view)), gone: true });
  };
  return {
    /** A view shown or drawn again: what changed in each of its surfaces since it was last sent. A surface that is no
     *  surface (a host's own binding of an ask) is not streamed. */
    shown(v: Shown): void {
      const wide = stateOf(v.wide),
        compact = stateOf(v.compact);
      if (!wide || !compact) return;
      const was = views.get(v.name);
      const next: Sent = {
        rev: (was?.rev ?? 0) + 1,
        wide: renamed(wide, v.name),
        compact: renamed(compact, compactSurfaceId(v.name)),
        also: alsoOf(v),
      };
      views.set(v.name, next);
      send({
        view: v.name,
        rev: next.rev,
        wide: surfaceDelta(was?.wide, next.wide),
        compact: surfaceDelta(was?.compact, next.compact),
        ...next.also,
      });
    },
    /** The window's layout as it is now: a view that was in it and is not any more has left, and its surfaces go. */
    placed(state: ShellState): void {
      const now = new Set(state.views.map((v) => v.name));
      for (const name of placed) if (!now.has(name)) gone(name);
      placed = now;
    },
    /** A view that leaves the window without ever being in its layout (an ask a host draws itself), or for good. */
    gone,
    /** Every view the window holds, whole, for a window that opens late. */
    all: (): ViewUpdate[] => [...views].map(([view, s]) => whole(view, s, true)),
    /** A view (or every view) sent again whole: the window missed an update. False for a view it was never sent. */
    again(view?: string): boolean {
      const which = view === undefined ? [...views.keys()] : [view].filter((v) => views.has(v));
      for (const name of which) send(whole(name, views.get(name)!, true));
      return view === undefined || which.length > 0;
    },
  };
}
export type SurfaceSender = ReturnType<typeof surfaceSender>;

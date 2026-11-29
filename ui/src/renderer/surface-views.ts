// A window's views from a stream of A2UI messages (onSurface on the server): each view's two surfaces kept from the
// updates it is sent, and given whole, as a showing is, to what draws views (drawSurface, mountView, the shell), so a
// host may pass its window either. A gap in a view's updates asks for them again; until they come it keeps what it has.
import {
  applyMessages,
  compactSurfaceId,
  messagesOf,
  renamed,
  type SurfaceState,
  type SurfaceUpdate,
} from '../surface-stream.js';
import type { View } from './surface.js';

type Held = { rev: number; wide: SurfaceState; compact: SurfaceState; seq?: number; probes?: View['probes'] };

/** A view as a window draws it, from what is held of its surfaces: both under the view's name, as a showing has them. */
const viewOf = (name: string, h: Held): View => ({
  name,
  wide: messagesOf(renamed(h.wide, name)),
  compact: messagesOf(renamed(h.compact, name)),
  ...(h.seq === undefined ? {} : { seq: h.seq }),
  ...(h.probes ? { probes: h.probes } : {}),
});

/** The views a window holds from a stream. apply takes each update as it comes and gives the view to draw now, when the
 *  update changed it: none when it is gone, or when the update came after a gap (or before the view came whole) and is
 *  asked for again, for resync: send the window's { type: 'resync', view } to the session. */
export function surfaceViews(o: { resync?: (view: string) => void } = {}) {
  const held = new Map<string, Held>();
  return {
    apply(u: SurfaceUpdate): View | undefined {
      const was = held.get(u.view);
      if (u.gone) {
        held.delete(u.view);
        return undefined;
      }
      if (!u.reset && u.rev !== (was?.rev ?? 0) + 1) {
        o.resync?.(u.view);
        return undefined;
      } // kept as it was
      const base = u.reset ? undefined : was;
      const wide = applyMessages(base?.wide, u.wide, u.view),
        compact = applyMessages(base?.compact, u.compact, compactSurfaceId(u.view));
      if (!wide || !compact) {
        held.delete(u.view);
        return undefined;
      }
      const next: Held = {
        rev: u.rev,
        wide,
        compact,
        ...(u.seq === undefined ? {} : { seq: u.seq }),
        ...(u.probes ? { probes: u.probes as View['probes'] } : {}),
      };
      held.set(u.view, next);
      return viewOf(u.view, next);
    },
    /** The view held under a name, as it would be drawn now. */
    view: (name: string): View | undefined => {
      const h = held.get(name);
      return h && viewOf(name, h);
    },
  };
}

// A result that grows while its call runs (memoryResults().append, then ui.result again): each view that shows it is
// drawn again where it is, at most once every GROW_MS, so a host that takes the stream (onSurface) is sent the rows or
// text that came, and one that takes whole showings (onView) the view as it is now.
import { panelsOf } from '../cards.js';
import { drawAgain } from './template-updates.js';
import type { Session } from './state.js';

/** How often, at most, a view that shows a growing result is drawn again. */
const GROW_MS = 80;

/** A result said again: if it is still arriving, or has just stopped, each view that shows it is drawn again soon. */
export const grew = (session: Session, id: string): void => {
  const e = session.results.get(id);
  if (session.closed || e?.kind !== 'result') return;
  if (e.partial) session.growing.add(id);
  else if (!session.growing.delete(id)) return; // it never grew here, or its last part is drawn already
  for (const [name, spec] of session.shown) {
    if (session.regrow.has(name) || !panelsOf(spec).some((p) => p.from === id)) continue;
    session.regrow.set(
      name,
      setTimeout(() => {
        session.regrow.delete(name);
        if (!session.closed) void drawAgain(session, [name]);
      }, GROW_MS),
    );
  }
};

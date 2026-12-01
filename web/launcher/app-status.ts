// An app's dot on its box: what it says of itself as it runs (app.status on Skalet's local socket), by precedence:
// something waits for the person (Needs you), its work in progress (Working), else running (Running). And, as the
// launcher looks again while it shows, whether the boxes can stay and only their dots and states change, or the apps
// themselves changed and are drawn again. No DOM here: apps.ts draws it.

/** What the dot reads of an app: its service, its state, and what it last said of itself. */
export type Dotted = { static: boolean; state: string; busy?: number; needs?: number };

/** A dot's look and the words it carries for those who don't see its colour. */
export type Dot = { kind: 'needs' | 'working' | 'running'; label: string };

/** An app's dot, or none: a static app, or a service that isn't running, has none. */
export function dotOf(app: Dotted): Dot | null {
  if (app.static || app.state !== 'running') return null;
  if ((app.needs ?? 0) > 0) return { kind: 'needs', label: 'Needs you' };
  if ((app.busy ?? 0) > 0) return { kind: 'working', label: 'Working' };
  return { kind: 'running', label: 'Running' };
}

/** What a box shows that never changes while the app stays as installed: anything else is its dot and its state. */
type Shape = {
  id: string;
  name: string;
  version: string;
  description: string;
  icon: string | null;
  static: boolean;
  open: string | null;
  tools: number;
  toolsOn: boolean;
  listeners: readonly { name: string; audience: string; url: string | null }[];
};

const shapeOf = (app: Shape) =>
  JSON.stringify([
    app.id,
    app.name,
    app.version,
    app.description,
    app.icon,
    app.static,
    app.open,
    app.tools,
    app.toolsOn,
    app.listeners.map((listener) => [listener.name, listener.audience, listener.url]),
  ]);

/** Whether the apps looked at again are the same apps, in the same order, as installed: their boxes stay, and only
 *  their dots and states change. Otherwise the launcher draws them all again. */
export function sameApps(before: readonly Shape[], after: readonly Shape[]): boolean {
  return before.length === after.length && before.every((app, at) => shapeOf(app) === shapeOf(after[at] ?? app));
}

/** What a box shows that never changes while the app stays as installed: anything else is its problem. */
type Shape = {
  id: string;
  name: string;
  version: string;
  description: string;
  icon: string | null;
  open: string | null;
  listeners: readonly { name: string; audience: string; url: string | null }[];
};

const shapeOf = (app: Shape) =>
  JSON.stringify([
    app.id,
    app.name,
    app.version,
    app.description,
    app.icon,
    app.open,
    app.listeners.map((listener) => [listener.name, listener.audience, listener.url]),
  ]);

/** Whether the apps looked at again are the same apps, in the same order, as installed: their boxes stay, and only
 *  what each says of a problem changes. Otherwise the launcher draws them all again. */
export function sameApps(before: readonly Shape[], after: readonly Shape[]): boolean {
  return before.length === after.length && before.every((app, at) => shapeOf(app) === shapeOf(after[at] ?? app));
}

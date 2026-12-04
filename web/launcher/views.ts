// The visible renderer gets snapshots only. Saving is the person's action; a temporary view lives in this window.
export type TaskView = { title: string; panes: { title: string; html: string }[] };
const PREFIX = 'skalet.kept-view.';
const field = (v: unknown, k: string): unknown => (v && typeof v === 'object' ? Reflect.get(v, k) : undefined);
const title = (s: unknown): s is string => typeof s === 'string' && s.trim() !== '' && Array.from(s).length <= 100;

export function readView(input: unknown): TaskView | undefined {
  const name = field(input, 'title');
  const panes = field(input, 'panes');
  if (!title(name) || !Array.isArray(panes) || panes.length < 1 || panes.length > 4) return undefined;
  const result: TaskView = { title: name, panes: [] };
  for (const pane of panes as unknown[]) {
    const heading = field(pane, 'title'),
      html = field(pane, 'html');
    if (
      !title(heading) ||
      typeof html !== 'string' ||
      !html.trim() ||
      html.length > 262144 ||
      Array.from(html).length > 131072
    )
      return undefined;
    result.panes.push({ title: heading, html });
  }
  return result;
}

export function savedViews(storage: Storage): Map<string, TaskView> {
  const views = new Map<string, TaskView>();
  for (let i = 0; i < storage.length; i++) {
    const key = storage.key(i);
    if (!key?.startsWith(PREFIX)) continue;
    try {
      const view = readView(JSON.parse(storage.getItem(key) ?? 'null'));
      if (view) views.set(key.slice(PREFIX.length), view);
    } catch {
      /* An unreadable record cannot prevent another view opening. */
    }
  }
  return views;
}

export function keepView(storage: Storage, id: string, view: TaskView | null) {
  if (view) storage.setItem(PREFIX + id, JSON.stringify(view));
  else storage.removeItem(PREFIX + id);
}

/** Entries the trusted menu offers as places in the current window. */
export function keptMenuEntries(): HTMLButtonElement[] {
  return Array.from(document.querySelectorAll<HTMLButtonElement>('#saved-views button[data-view]'));
}

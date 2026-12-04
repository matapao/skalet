import type { Setups } from './layout/setups.ts';
import { ownerFetch } from '../shared/browser.ts';
import { keepView, readView, savedViews, type TaskView } from './views.ts';

type RecordState = { revision: number; layout: unknown; views: Record<string, unknown> };
const LEGACY = 'skalet-workspace-v1';
const views = new Map<string, TaskView>();
export const keptViews = () => views as ReadonlyMap<string, TaskView>;
let revision = 0;
let legacy: unknown;
function apply(state: RecordState) {
  revision = state.revision;

  views.clear();
  for (const [id, value] of Object.entries(state.views ?? {})) {
    const v = readView(value);
    if (v) views.set(id, v);
  }
}
export async function workspaceReady() {
  const response = await ownerFetch('/api/workspace');
  if (!response.ok) throw new Error('The workspace could not be loaded.');
  const state = (await response.json()) as RecordState;
  apply(state);
  let storage: Storage;
  try {
    storage = localStorage;
  } catch {
    return;
  }
  if (!state.layout) {
    try {
      const value = storage.getItem(LEGACY);
      if (value) legacy = JSON.parse(value) as unknown;
    } catch {
      /* Corrupt old layouts open at Single. */
    }
  }
  for (const [id, v] of savedViews(storage)) {
    if (!views.has(id)) {
      try {
        await saveView(id, v);
      } catch {
        continue;
      }
    }
    keepView(storage, id, null);
  }
}
export async function saveView(id: string, view: TaskView | null) {
  const response = await ownerFetch(
    '/api/workspace/views/' + encodeURIComponent(id),
    view
      ? { method: 'PUT', headers: { 'content-type': 'application/json' }, body: JSON.stringify(view) }
      : { method: 'DELETE' },
  );
  if (!response.ok) throw new Error('Could not save the view.');
  if (view) views.set(id, view);
  else views.delete(id);
  document.dispatchEvent(new Event('skalet:saved-views'));
}

type CurrentLayout = { layout: Setups; pages: string[]; visible: boolean };
let edits = Promise.resolve(),
  epoch = 0;
export function editWorkspace(action: { scope: string; do: string }, show: (state: CurrentLayout) => void) {
  const queued = epoch;
  edits = edits
    .then(async () => {
      if (queued !== epoch) return;
      const send = (body: object) =>
        ownerFetch('/api/workspace/actions', {
          method: 'POST',
          headers: { 'If-Match': JSON.stringify(String(revision)), 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        });
      let response = await send(legacy && action.do === 'boot' ? { ...action, legacy } : action);
      // An edit planned against another window's layout cannot be replayed safely.
      if (response.status === 409) {
        epoch++;
        apply((await response.json()) as RecordState);
        response = await send({ scope: 'workspace', do: 'sync' });
      }
      if (!response.ok) throw new Error('The workspace layout could not be saved.');
      const state = (await response.json()) as { revision: number; layout: CurrentLayout };
      revision = state.revision;
      if (legacy) {
        legacy = undefined;
        try {
          localStorage.removeItem(LEGACY);
        } catch {
          /* Storage is optional. */
        }
      }
      show(state.layout);
    })
    .catch(() => {
      epoch++;
      document.dispatchEvent(new Event('skalet:layout-save-failed'));
    });
}

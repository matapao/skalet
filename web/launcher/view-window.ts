import { byId, el } from '../shared/dom.ts';
import type { TaskView } from './views.ts';
import { keptViews, saveView } from './workspace-store.ts';
import { viewFrames } from './view-frames.ts';

function action(label: string, act: () => void) {
  const node = el('button', { type: 'button' }, label);
  node.addEventListener('click', act);
  return node;
}

export function viewWindow(): (view: TaskView) => void {
  const shelf = byId('saved-views');
  const open = new Map<string, TaskView>();
  const kept = keptViews();
  let active = '';
  const name = el('h2', { id: 'view-title' });
  const tabs = el('nav', { 'aria-label': 'Open views', class: 'view-tabs' });
  let content: ReturnType<typeof viewFrames> | undefined;
  const status = el('span', { role: 'status' });
  const save = action('Keep view', () => {
    const value = open.get(active);
    if (!value) return;
    save.disabled = true;
    void saveView(active, kept.has(active) ? null : value)
      .then(controls, () => {
        status.textContent = 'Could not save this view. It is still open.';
      })
      .finally(() => {
        save.disabled = false;
      });
  });
  const menu = action('App menu', () => {
    dialog.close();
    const home = byId('app-menu');
    if (!home.hidden) home.click();
    else location.assign('/');
  });
  const close = action('Close', () => {
    open.delete(active);
    const next = open.keys().next();
    if (next.done) dialog.close();
    else present(next.value);
  });
  const dialog = el(
    'dialog',
    { id: 'view-window', 'aria-labelledby': 'view-title' },
    el('header', { class: 'dialog-head' }, name, menu, save, close),
    tabs,
    status,
  );
  document.body.append(dialog);
  function controls() {
    const current = open.get(active);
    name.textContent = current?.title ?? '';
    save.textContent = kept.has(active) ? 'Forget saved view' : 'Keep view';
    tabs.hidden = open.size < 2;
    tabs.replaceChildren(
      ...[...open].map(([id, view]) => {
        const tab = action(view.title, () => present(id));
        if (id === active) tab.setAttribute('aria-current', 'page');
        return tab;
      }),
    );
    const available = new Map([...kept, ...open]);
    shelf.hidden = !available.size;
    shelf.replaceChildren(
      el('h2', {}, open.size ? 'Views' : 'Kept views'),
      ...[...available].map(([id, view]) => {
        const entry = action(view.title, () => {
          open.set(id, view);
          present(id);
        });
        if (kept.has(id)) entry.dataset.view = id;
        return entry;
      }),
    );
    document.dispatchEvent(new Event('skalet:kept-views'));
  }
  function present(id: string) {
    const view = open.get(id);
    if (!view) return;
    active = id;
    status.textContent = '';
    content?.close();
    controls();
    content = viewFrames(view);
    dialog.insertBefore(content.grid, status);
    if (!dialog.open) dialog.showModal();
    content.show(true);
    close.focus();
  }
  dialog.addEventListener('cancel', (event) => {
    event.preventDefault();
    close.click();
  });
  dialog.addEventListener('close', () => {
    if (dialog.open) return;
    content?.close();
    content = undefined;
    active = '';
    controls();
  });
  document.addEventListener('skalet:saved-views', controls);
  window.addEventListener('pagehide', () => {
    content?.close();
    open.clear();
  });
  controls();
  return (view) => {
    const id = crypto.randomUUID();
    open.set(id, view);
    present(id);
  };
}

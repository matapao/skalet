import { ownerFetch } from '../shared/browser.ts';
// The launcher's home: each installed app as a box that opens it on its own origin, its few actions behind ⋯, and a
// box to add one: the app downloaded from its maker's site, uploaded (.tgz). While the launcher shows, it looks at the
// apps again every LIVE_MS and changes what each box says of a problem in place (app-status.ts). The apps as last
// drawn are installedApps(), and 'skalet:apps' on the document says they were drawn again.
import { api } from '../shared/api.ts';
import { dialogById, el, showError } from '../shared/dom.ts';
import { fragment } from './fragments.ts';
import { sameApps } from './app-status.ts';

type Listener = { name: string; audience: string; url: string | null };
export type AppView = {
  id: string;
  name: string;
  version: string;
  description: string;
  icon: string | null;
  problem: string | null;
  open: string | null;
  listeners: Listener[];
};
/** One action in an app's menu, from a part of the build (parts.ts). */
export type AppAction = { label: string; run: () => Promise<unknown> };

/** A colour of its own for an app with no icon, from its id. */
function hue(id: string) {
  let value = 0;
  for (const char of id) value = (value * 31 + (char.codePointAt(0) ?? 0)) % 360;
  return value;
}

const icons = new Map<string, Promise<string>>();
function loadIcon(app: AppView): Promise<string> {
  const key = app.id + '@' + app.version;
  const known = icons.get(key);
  if (known) return known;
  const url = '/api/apps/' + encodeURIComponent(app.id) + '/icon';
  const loaded = ownerFetch(url).then(async (response) => {
    if (!response.ok) throw new Error('Icon unavailable');
    const blob = await response.blob();
    return await new Promise<string>((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () =>
        typeof reader.result === 'string' ? resolve(reader.result) : reject(new Error('Unreadable icon'));
      reader.onerror = () => reject(new Error('Unreadable icon'));
      reader.readAsDataURL(blob);
    });
  });
  icons.set(key, loaded);
  void loaded.catch(() => icons.delete(key));
  return loaded;
}

export function icon(app: AppView) {
  const box = el('span', { class: 'tile-icon', 'aria-hidden': 'true' });
  box.textContent = app.name.slice(0, 1).toUpperCase();
  box.style.setProperty('--hue', String(hue(app.id)));
  if (app.icon)
    void loadIcon(app).then(
      (src) => box.replaceChildren(el('img', { src, alt: '' })),
      () => undefined,
    );
  return box;
}

/** The actions the parts of the build add to an app's menu (parts.ts). */
const partActions: ((app: AppView) => AppAction[])[] = [];

export function addAppActions(actions: (app: AppView) => AppAction[]) {
  partActions.push(actions);
}

let installed: readonly AppView[] = [];
export const installedApps = () => installed;
let closeMenu: (() => void) | undefined;
document.addEventListener('click', () => closeMenu?.());
document.addEventListener('keydown', (event) => {
  if (event.key === 'Escape') closeMenu?.();
});

async function act(app: AppView, action: string) {
  if (action === 'remove' && confirm('Remove ' + app.name + '? Its data is kept aside.'))
    await api('/api/apps/' + encodeURIComponent(app.id), undefined, 'DELETE');
}

function wire(list: HTMLElement, tile: HTMLElement, app: AppView) {
  tile.querySelector('[data-icon]')!.replaceWith(icon(app));
  tile
    .querySelector('a')
    ?.addEventListener('click', () => document.dispatchEvent(new CustomEvent('skalet:opened', { detail: app.id })));
  const more = tile.querySelector<HTMLButtonElement>('.more')!;
  more.onclick = (event) => {
    event.stopPropagation();
    const open = more.getAttribute('aria-expanded') === 'true';
    closeMenu?.();
    if (open) return;
    const current = installed.find((a) => a.id === app.id) ?? app;
    const menu = tile.querySelector('template')!.content.cloneNode(true) as DocumentFragment;
    const ul = menu.querySelector('ul')!;
    const run = (fn: () => Promise<unknown>) => {
      closeMenu?.();
      void fn()
        .then(() => renderApps(list))
        .catch(showError);
    };
    for (const item of ul.querySelectorAll<HTMLButtonElement>('[data-action]'))
      item.onclick = () => run(() => act(current, item.dataset.action!));
    for (const part of partActions)
      for (const action of part(current)) {
        const item = el('button', { role: 'menuitem', type: 'button' }, action.label);
        item.onclick = () => run(action.run);
        ul.lastElementChild?.before(el('li', { role: 'none' }, item));
      }
    tile.append(ul);
    more.setAttribute('aria-expanded', 'true');
    closeMenu = () => {
      ul.remove();
      more.setAttribute('aria-expanded', 'false');
      closeMenu = undefined;
      more.focus();
    };
    ul.querySelector('button')?.focus();
  };
}

let generation = 0;
export async function renderApps(list: HTMLElement) {
  const id = ++generation;
  const { content } = await fragment('/api/apps');
  if (id !== generation) return;
  const rows = [...content.querySelectorAll<HTMLElement>('[data-model]')];
  const apps = rows.map((row) => JSON.parse(row.dataset.model!) as AppView);
  if (!list.childElementCount || !sameApps(installed, apps)) {
    closeMenu?.();
    rows.forEach((row, i) => wire(list, row, apps[i]!));
    content.querySelector<HTMLButtonElement>('.add button')!.onclick = () => dialogById('add').showModal();
    list.replaceChildren(content);
    installed = apps;
    document.dispatchEvent(new Event('skalet:apps'));
  } else {
    for (const [i, row] of rows.entries()) {
      const old = list.children[i] as HTMLElement;
      if (old.dataset.model === row.dataset.model) continue;
      old.dataset.model = row.dataset.model!;
      old.querySelector('.tile-state')?.replaceWith(row.querySelector('.tile-state')!);
      old.querySelector('template')?.replaceWith(row.querySelector('template')!);
    }
    installed = apps;
  }
}

const LIVE_MS = 2000;

/** Keeps the apps' boxes live while the launcher shows, and looks no more while it is hidden. */
export function watchApps(list: HTMLElement) {
  let timer: ReturnType<typeof setInterval> | undefined;
  // A look that fails is quiet: the next one tries again, and the launcher's own requests say what is wrong.
  const look = () => void renderApps(list).catch(() => undefined);
  const follow = () => {
    clearInterval(timer);
    timer = undefined;
    if (document.visibilityState !== 'visible') return;
    look();
    timer = setInterval(look, LIVE_MS);
  };
  document.addEventListener('visibilitychange', follow);
  if (document.visibilityState === 'visible') timer = setInterval(look, LIVE_MS);
}

/** The dialog that adds an app: a package chosen, or dropped on it. */
export function addDialog(refresh: () => void) {
  const dialog = dialogById('add');
  const drop = dialog.querySelector('.drop');
  const file = dialog.querySelector('input[type=file]');
  if (!(drop instanceof HTMLElement) || !(file instanceof HTMLInputElement)) return;
  const upload = (chosen: File | undefined) => {
    if (!chosen) return;
    ownerFetch('/api/apps', { method: 'POST', headers: { 'content-type': 'application/gzip' }, body: chosen })
      .then(async (response) => {
        if (!response.ok)
          throw new Error(((await response.json()) as { error?: string }).error ?? 'The install failed.');
        dialog.close();
        refresh();
      })
      .catch(showError)
      .finally(() => {
        file.value = '';
      });
  };
  file.addEventListener('change', () => upload(file.files?.[0]));
  drop.addEventListener('dragover', (event) => {
    event.preventDefault();
    drop.classList.add('over');
  });
  drop.addEventListener('dragleave', () => drop.classList.remove('over'));
  drop.addEventListener('drop', (event) => {
    event.preventDefault();
    drop.classList.remove('over');
    upload(event.dataTransfer?.files[0]);
  });
}

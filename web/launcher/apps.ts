// The launcher's home: each installed app as a box that opens it on its own origin, its few actions behind ⋯, its dot
// (app-status.ts), and a box to add one: the app downloaded from its maker's site, uploaded (.tgz). While the launcher
// shows, it looks at the apps again every LIVE_MS and changes dots and states in place. The apps as last drawn are
// installedApps(), and 'skalet:apps' on the document says they were drawn again.
import { api } from '../shared/api.ts';
import { dialogById, el, showError } from '../shared/dom.ts';
import { dotOf, sameApps } from './app-status.ts';

type Listener = { name: string; audience: string; url: string | null };
export type AppView = {
  id: string;
  name: string;
  version: string;
  description: string;
  icon: string | null;
  state: string;
  problem: string | null;
  static: boolean;
  open: string | null;
  listeners: Listener[];
  tools: number;
  toolsOn: boolean;
  /** What the app last said of itself as it runs: its work in progress, and what waits for the person (none from a
   *  Skalet older than app.status's). */
  busy?: number;
  needs?: number;
};
type Action = { label: string; run: () => Promise<unknown>; kind?: string };

/** A colour of its own for an app with no icon, from its id. */
function hue(id: string) {
  let value = 0;
  for (const char of id) value = (value * 31 + (char.codePointAt(0) ?? 0)) % 360;
  return value;
}

/** An app's icon: its own, or its first letter on a colour of its own. */
export function icon(app: AppView) {
  const box = el('span', { class: 'tile-icon', 'aria-hidden': 'true' });
  if (app.icon) box.append(el('img', { src: app.icon, alt: '' }));
  else {
    box.textContent = app.name.slice(0, 1).toUpperCase();
    box.style.setProperty('--hue', String(hue(app.id)));
  }
  return box;
}

/** What a box says of its app: only what the owner should know. A service that isn't running starts when opened. */
function state(app: AppView): [string, string] {
  if (app.state === 'crashed') return ['Stopped after crashing', 'crashed'];
  if (app.state === 'starting') return ['Starting…', ''];
  if (app.problem && app.state !== 'running') return [app.problem, 'crashed'];
  return ['', ''];
}

async function showLog(app: AppView) {
  const response = await fetch('/api/apps/' + app.id + '/log');
  const text = await response.text();
  const dialog = dialogById('log');
  dialog.querySelector('h2')?.replaceChildren(app.name + ': log');
  dialog.querySelector('pre')?.replaceChildren(text || 'Nothing logged yet.');
  dialog.showModal();
}

/** The actions the parts of the build add to an app's menu (parts.ts). */
const partActions: ((app: AppView) => Action[])[] = [];

export function addAppActions(actions: (app: AppView) => Action[]) {
  partActions.push(actions);
}

function actions(app: AppView): Action[] {
  const list: Action[] = [];
  const call = (route: string) => () => api('/api/apps/' + app.id + route, {});
  if (!app.static) {
    if (app.state === 'running' || app.state === 'starting') {
      list.push({ label: 'Stop', run: call('/stop') }, { label: 'Restart', run: call('/restart') });
    } else list.push({ label: 'Start', run: call('/start') });
    list.push({ label: 'Show its log', run: () => showLog(app) });
  }
  if (app.tools > 0)
    list.push({
      label: app.toolsOn ? 'Stop my agents using its tools' : 'Let my agents use its tools',
      run: () => api('/api/apps/' + app.id + '/tools', { on: !app.toolsOn }),
    });
  for (const more of partActions) list.push(...more(app));
  list.push({
    label: 'Remove…',
    kind: 'danger',
    run: async () => {
      if (confirm('Remove ' + app.name + '? Its data is kept aside.'))
        await api('/api/apps/' + app.id, undefined, 'DELETE');
    },
  });
  return list;
}

/** The one menu open, closed by Escape, a click elsewhere, or opening another. */
let closeMenu: (() => void) | null = null;
document.addEventListener('click', (event) => {
  if (closeMenu && !event.composedPath().some((node) => node instanceof HTMLElement && node.classList.contains('menu')))
    closeMenu();
});
document.addEventListener('keydown', (event) => {
  if (event.key === 'Escape' && closeMenu) closeMenu();
});

function more(app: AppView, tile: HTMLElement, refresh: () => void) {
  const button = el(
    'button',
    {
      class: 'more',
      type: 'button',
      'aria-label': 'More for ' + app.name,
      'aria-haspopup': 'menu',
      'aria-expanded': 'false',
    },
    '⋯',
  );
  button.addEventListener('click', (event) => {
    event.stopPropagation();
    const wasOpen = button.getAttribute('aria-expanded') === 'true';
    closeMenu?.();
    if (wasOpen) return;
    const menu = el('ul', { class: 'menu', role: 'menu', 'aria-label': app.name });
    for (const action of actions(app)) {
      const item = el(
        'button',
        { type: 'button', role: 'menuitem', ...(action.kind ? { class: action.kind } : {}) },
        action.label,
      );
      item.addEventListener('click', () => {
        closeMenu?.();
        action.run().then(refresh, showError);
      });
      menu.append(el('li', { role: 'none' }, item));
    }
    tile.append(menu);
    button.setAttribute('aria-expanded', 'true');
    closeMenu = () => {
      menu.remove();
      button.setAttribute('aria-expanded', 'false');
      closeMenu = null;
    };
    menu.querySelector('button')?.focus();
  });
  return button;
}

function tile(app: AppView, refresh: () => void) {
  const item = el('li', { class: 'tile', 'data-app': app.id });
  const [said, kind] = state(app);
  const content = [
    icon(app),
    el('span', { class: 'tile-name' }, app.name),
    el('span', { class: 'tile-state ' + kind }, said),
  ];
  const running = dot(app);
  if (app.open) {
    const open = el(
      'a',
      { class: 'tile-open', href: app.open, target: '_blank', rel: 'noopener', title: app.description },
      running,
      ...content,
    );
    open.addEventListener('click', () => document.dispatchEvent(new CustomEvent('skalet:opened', { detail: app.id })));
    item.append(open);
  } else item.append(el('div', { class: 'tile-open', title: app.description }, running, ...content));
  item.append(more(app, item, refresh));
  return item;
}

function addTile() {
  const open = el(
    'button',
    { class: 'tile-open', type: 'button' },
    el('span', { class: 'tile-icon', 'aria-hidden': 'true' }, '+'),
    el('span', { class: 'tile-name' }, 'Add an app'),
  );
  open.addEventListener('click', () => dialogById('add').showModal());
  return el('li', { class: 'tile add' }, open);
}

let installed: readonly AppView[] = [];

/** The apps as the launcher last drew them. */
export function installedApps(): readonly AppView[] {
  return installed;
}

/** An app's dot, with the words its colour says, or none. */
function dot(app: AppView): HTMLElement | null {
  const shown = dotOf(app);
  if (!shown) return null;
  return el('span', { class: 'dot ' + shown.kind, title: shown.label, role: 'img', 'aria-label': shown.label });
}

function draw(list: HTMLElement, apps: AppView[]) {
  const refresh = () => void renderApps(list).catch(showError);
  installed = apps;
  list.replaceChildren(...apps.map((app) => tile(app, refresh)), addTile());
  document.dispatchEvent(new Event('skalet:apps'));
}

export async function renderApps(list: HTMLElement) {
  const { apps } = await api<{ apps: AppView[] }>('/api/apps');
  draw(list, apps);
}

/** How often the launcher looks at the apps again while it shows: a dot that turns to Working or Needs you is seen
 *  within this, and each look is one small request on this computer's loopback. */
const LIVE_MS = 2000;

/** Looks at the apps again: the same apps keep their boxes (a menu open stays open), and only their dots and states
 *  change; apps that came, went or changed are drawn again. */
async function lookAgain(list: HTMLElement) {
  const { apps } = await api<{ apps: AppView[] }>('/api/apps');
  if (!sameApps(installed, apps)) {
    draw(list, apps);
    return;
  }
  installed = apps;
  for (const app of apps) {
    const item = list.querySelector(`li[data-app="${CSS.escape(app.id)}"]`);
    const open = item?.querySelector('.tile-open');
    if (!item || !open) continue;
    item.querySelector('.dot')?.remove();
    const shown = dot(app);
    if (shown) open.prepend(shown);
    const [said, kind] = state(app);
    const line = item.querySelector('.tile-state');
    if (line) {
      line.textContent = said;
      line.className = 'tile-state ' + kind;
    }
  }
}

/** Keeps the apps' dots and states live while the launcher shows, and looks no more while it is hidden. */
export function watchApps(list: HTMLElement) {
  let timer: ReturnType<typeof setInterval> | undefined;
  // A look that fails is quiet: the next one tries again, and the launcher's own requests say what is wrong.
  const look = () => void lookAgain(list).catch(() => undefined);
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
    fetch('/api/apps', { method: 'POST', headers: { 'content-type': 'application/gzip' }, body: chosen })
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

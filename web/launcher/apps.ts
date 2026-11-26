// The launcher's list of installed apps: each opens on its own origin, and its owner starts, stops, updates and
// removes it here. A package installs by upload (.tgz); a folder installs with `skalet install <folder>`.
import { api } from '../shared/api.ts';
import { el, showError } from '../shared/dom.ts';

type Listener = { name: string; audience: 'owner' | 'lan'; url: string | null };
export type AppView = {
  id: string; name: string; version: string; description: string; icon: string | null; state: string;
  problem: string | null; static: boolean; open: string | null; listeners: Listener[];
};

function icon(app: AppView) {
  const box = el('span', { class: 'icon', 'aria-hidden': 'true' });
  if (app.icon) box.append(el('img', { src: app.icon, alt: '' }));
  else box.textContent = app.name.slice(0, 1).toUpperCase();
  return box;
}

function action(label: string, run: () => Promise<unknown>, refresh: () => void, kind = '') {
  const button = el('button', kind ? { class: kind } : {}, label);
  button.addEventListener('click', () => {
    button.disabled = true;
    run().then(refresh, (error: unknown) => {
      showError(error);
      button.disabled = false;
    });
  });
  return button;
}

function row(app: AppView, refresh: () => void) {
  const guests = app.listeners.filter((listener) => listener.audience === 'lan' && listener.url)
    .map((listener) => el('p', { class: 'muted' }, 'Guests: ', el('a', { href: listener.url ?? '' }, listener.url ?? '')));
  const about = el('div', {},
    el('strong', {}, app.name), ' ', el('small', { class: 'muted' }, app.version + (app.static ? '' : ' · ' + app.state)),
    el('p', { class: 'muted' }, app.description), ...guests,
    app.problem ? el('p', { class: 'problem' }, app.problem) : null);
  const buttons = el('div', { class: 'row' });
  if (app.open) {
    const open = el('a', { href: app.open, target: '_blank', rel: 'noopener', class: 'button primary' }, 'Open');
    open.addEventListener('click', () => document.dispatchEvent(new CustomEvent('skalet:opened', { detail: app.id })));
    buttons.append(open);
  }
  if (!app.static) {
    buttons.append(app.state === 'running' || app.state === 'starting'
      ? action('Stop', () => api('/api/apps/' + app.id + '/stop', {}), refresh)
      : action('Start', () => api('/api/apps/' + app.id + '/start', {}), refresh));
    buttons.append(action('Log', async () => {
      const response = await fetch('/api/apps/' + app.id + '/log');
      const pre = el('pre', { class: 'log' }, await response.text() || 'Nothing logged yet.');
      about.append(pre);
    }, () => undefined));
  }
  buttons.append(action('Remove', async () => {
    if (!confirm('Remove ' + app.name + '? Its data is kept aside.')) return;
    await api('/api/apps/' + app.id, undefined, 'DELETE');
  }, refresh, 'danger'));
  return el('li', {}, icon(app), about, buttons);
}

export async function renderApps(box: HTMLElement) {
  const refresh = () => void renderApps(box).catch(showError);
  const { apps } = await api<{ apps: AppView[] }>('/api/apps');
  const list = apps.length
    ? el('ul', { class: 'apps' }, ...apps.map((app) => row(app, refresh)))
    : el('p', { class: 'muted' }, 'No apps are installed yet.');
  const file = el('input', { type: 'file', accept: '.tgz,application/gzip', id: 'package' });
  file.addEventListener('change', () => {
    const chosen = file.files?.[0];
    if (!chosen) return;
    fetch('/api/apps', { method: 'POST', headers: { 'content-type': 'application/gzip' }, body: chosen })
      .then(async (response) => {
        if (!response.ok) throw new Error(((await response.json()) as { error?: string }).error ?? 'The install failed.');
        refresh();
      }).catch(showError);
  });
  const install = el('div', { class: 'row install' }, el('label', { for: 'package' }, 'Install a package (.tgz)'), file,
    el('small', { class: 'muted' }, 'or ', el('code', {}, 'skalet install <folder>')));
  box.replaceChildren(list, install);
}

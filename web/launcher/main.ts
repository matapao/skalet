// The launcher: Skalet's main page for its owner, on loopback. The apps come first, as boxes that open them; the
// sidebar and settings remain accessible inside both the browser tab and the installed web app.
import { browserReady, useTicket } from '../shared/browser.ts';
import { workspaceReady } from './workspace-store.ts';
import { api } from '../shared/api.ts';
import { byId, el, showError } from '../shared/dom.ts';
import { addAppActions, addDialog, renderApps, watchApps } from './apps.ts';
import { doorPanel } from './door.ts';
import { workspacePages } from './workspace-pages.ts';
import type { LauncherPart } from './parts.ts';
import { settings } from './settings.ts';
import { POPPED_OUT, sidebar } from './sidebar.ts';
import { showSuggestions } from './suggestions.ts';

type Health = { skalet: string };

/** Starts the launcher with the parts of its variant. The suggestions shown are those the owner has on, Skalet's own
 *  and each app's, as the server sends them: none, when every one is off. */
export async function start(parts: LauncherPart[]) {
  if ('serviceWorker' in navigator)
    void navigator.serviceWorker.register('/workspace-worker.js').catch(() => undefined);
  if (!(await browserReady())) {
    const message = byId('status');
    message.textContent = 'Use Open Skalet to authorize this browser.';
    const input = el('input', {
      type: 'password',
      placeholder: 'One-time code',
      'aria-label': 'One-time code',
      autocomplete: 'off',
      required: '',
    });
    const submit = el('button', { type: 'submit' }, 'Open workspace');
    const form = el(
      'form',
      { class: 'browser-pair' },
      el(
        'p',
        {},
        'To authorize this window, run skalet open --pair on the workspace computer and paste the code here.',
      ),
      input,
      submit,
    );
    form.addEventListener('submit', (event) => {
      event.preventDefault();
      const value = input.value.trim();
      input.value = '';
      void useTicket(value)
        .then((ok) => {
          if (ok) {
            form.remove();
            message.textContent = '';
            void start(parts).catch(showError);
          } else message.textContent = 'That code has expired or has already been used.';
        })
        .catch(showError);
    });
    message.after(form);
    return;
  }
  const health = await api<Health>('/api/health');
  const version = 'Skalet ' + health.skalet;
  byId('version').textContent = version;
  await workspaceReady();
  if (location.pathname + location.search === POPPED_OUT) {
    document.body.classList.add('alone');
    document.title = 'Skalet · Sidebar';
    sidebar(() => undefined, parts, true);
    return;
  }
  doorPanel(byId('door-button') as HTMLButtonElement);
  workspacePages();
  document.addEventListener('skalet:layout-save-failed', () =>
    showError(new Error('The workspace could not save this layout.')),
  );
  for (const part of parts) if (part.appActions) addAppActions(part.appActions);
  const refresh = () => {
    void renderApps(byId('apps')).catch(showError);
    void showSuggestions(refresh).catch(showError);
  };
  // What comes to the front, an app or the App menu, has the sidebar suggest what to do with it, when its suggestions
  // are on: heard from before the apps are drawn, as the workspace then shows what it was left with.
  document.addEventListener('skalet:opened', (event) => {
    if (event instanceof CustomEvent && typeof event.detail === 'string') {
      void showSuggestions(refresh, event.detail).catch(showError);
    }
  });
  await renderApps(byId('apps'));
  watchApps(byId('apps'));
  addDialog(refresh);
  sidebar(refresh, parts);
  settings(refresh, parts);
  await showSuggestions(refresh);
}

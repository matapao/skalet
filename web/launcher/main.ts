// The launcher: Skalet's main page for its owner, on loopback. The apps come first, as boxes that open them; the
// sidebar (Skalet's thread and every app's session) and the settings are one click away, top right. In the desktop
// app, the apps open in its window, below the launcher's bar (desktop.ts).
import { api } from '../shared/api.ts';
import { byId, showError } from '../shared/dom.ts';
import { addDialog, renderApps, watchApps } from './apps.ts';
import { desktopPages } from './desktop.ts';
import { settings, type Status } from './settings.ts';
import { POPPED_OUT, sidebar } from './sidebar.ts';
import { hideSuggestions, showSuggestions } from './suggestions.ts';

type Health = { skalet: string };

async function start() {
  const [health, status] = await Promise.all([api<Health>('/api/health'), api<Status>('/api/settings')]);
  const version = 'Skalet ' + health.skalet;
  byId('version').textContent = version;
  if (location.pathname + location.search === POPPED_OUT) {
    document.body.classList.add('alone');
    document.title = 'Skalet · Sidebar';
    sidebar(() => undefined, true);
    return;
  }
  desktopPages();
  let suggesting = status.suggestions;
  const refresh = () => {
    void renderApps(byId('apps')).catch(showError);
    if (suggesting) void showSuggestions(refresh).catch(showError);
  };
  await renderApps(byId('apps'));
  watchApps(byId('apps'));
  addDialog(refresh);
  sidebar(refresh);
  settings(
    () => version,
    (saved) => {
      suggesting = saved.suggestions;
      if (!suggesting) hideSuggestions();
      refresh();
    },
  );
  // Opening an app shows what to do with it, when suggestions are on.
  document.addEventListener('skalet:opened', (event) => {
    if (suggesting && event instanceof CustomEvent && typeof event.detail === 'string') {
      void showSuggestions(refresh, event.detail).catch(showError);
    }
  });
  if (suggesting) await showSuggestions(refresh);
}

start().catch(showError);

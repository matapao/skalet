// The launcher: Skalet's main page for its owner, on loopback. The apps come first, as boxes that open them; the
// sidebar (Skalet's thread and every app's session) and the settings are one click away, top right. In the desktop
// app, the apps open in its window, below the launcher's bar (desktop.ts). Each variant's entry (full.ts, first.ts)
// starts it with the parts it carries.
import { api } from '../shared/api.ts';
import { byId, showError } from '../shared/dom.ts';
import { addAppActions, addDialog, renderApps, watchApps } from './apps.ts';
import { desktopPages } from './desktop.ts';
import type { LauncherPart } from './parts.ts';
import { settings } from './settings.ts';
import { POPPED_OUT, sidebar } from './sidebar.ts';
import { showSuggestions } from './suggestions.ts';

type Health = { skalet: string };

/** Starts the launcher with the parts of its variant. The suggestions shown are those the owner has on, Skalet's own
 *  and each app's, as the server sends them: none, when every one is off. */
export async function start(parts: LauncherPart[]) {
  const health = await api<Health>('/api/health');
  const version = 'Skalet ' + health.skalet;
  byId('version').textContent = version;
  if (location.pathname + location.search === POPPED_OUT) {
    document.body.classList.add('alone');
    document.title = 'Skalet · Sidebar';
    sidebar(() => undefined, parts, true);
    return;
  }
  desktopPages();
  for (const part of parts) if (part.appActions) addAppActions(part.appActions);
  const refresh = () => {
    void renderApps(byId('apps')).catch(showError);
    void showSuggestions(refresh).catch(showError);
  };
  await renderApps(byId('apps'));
  watchApps(byId('apps'));
  addDialog(refresh);
  sidebar(refresh, parts);
  settings(() => version, refresh, parts);
  // Opening an app shows what to do with it, when its suggestions are on.
  document.addEventListener('skalet:opened', (event) => {
    if (event instanceof CustomEvent && typeof event.detail === 'string') {
      void showSuggestions(refresh, event.detail).catch(showError);
    }
  });
  await showSuggestions(refresh);
}

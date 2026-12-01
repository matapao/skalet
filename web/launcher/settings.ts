// The settings, behind the top bar's gear: the runtimes' sign-ins, the suggestions (Skalet's own, and each app's),
// and the sections the parts of the build add. Everything that isn't an app lives here, out of the way of the apps.
import { api } from '../shared/api.ts';
import { byId, dialogById, el, showError } from '../shared/dom.ts';
import type { AppView } from './apps.ts';
import { group, toggle } from './controls.ts';
import type { LauncherPart, Status } from './parts.ts';
import { renderRuntimes } from './runtimes.ts';

export type { Status } from './parts.ts';

/** The suggestions: Skalet's own, then each app's, every switch saving at once. */
function suggestions(status: Status, apps: AppView[], save: (update: Record<string, unknown>) => Promise<Status>) {
  return group(
    'Suggestions',
    el('p', { class: 'muted' }, 'What to do next, at the bottom of the launcher: Skalet’s own, and each app’s.'),
    toggle('suggestions-skalet', 'Skalet’s own', status.suggestions.skalet, (skalet) =>
      save({ suggestions: { skalet } }),
    ),
    ...apps.map((app) =>
      toggle('suggestions-' + app.id, app.name, !status.suggestions.off.includes(app.id), (on) =>
        save({ suggestions: { app: app.id, on } }),
      ),
    ),
  );
}

/** Wires the gear. changed runs once a setting the page shows has changed. */
export function settings(version: () => string, changed: (status: Status) => void, parts: LauncherPart[] = []) {
  const dialog = dialogById('settings');
  const body = byId('settings-body');
  const runtimes = el('div', {}, el('p', { class: 'muted' }, 'Looking for them…'));

  async function fill() {
    const [status, { apps }] = await Promise.all([api<Status>('/api/settings'), api<{ apps: AppView[] }>('/api/apps')]);
    const save = async (update: Record<string, unknown>) => {
      const saved = await api<Status>('/api/settings', update);
      for (const part of parts) part.saved?.(saved);
      changed(saved);
      return saved;
    };
    const context = { status, save, version: version() };
    body.replaceChildren(
      group(
        'Runtimes',
        el(
          'p',
          { class: 'muted' },
          'Claude Code and Codex run agents for the apps that ask for them. Sign in to each once, here.',
        ),
        runtimes,
      ),
      suggestions(status, apps, save),
      ...parts.map((part) => part.settings?.(context) ?? null).filter((section) => section !== null),
    );
  }

  byId('settings-button').addEventListener('click', () => {
    dialog.showModal();
    fill().catch(showError);
    renderRuntimes(runtimes).catch(showError);
  });
}

// The launcher: Skalet's main page for its owner, on loopback. It lists the installed apps and opens them, signs the
// owner in to the harnesses, and turns the network on or off for guests.
import { api } from '../shared/api.ts';
import { renderApps } from './apps.ts';
import { renderHarnesses } from './harnesses.ts';
import { sessionsButton } from './sessions.ts';
import { hideSuggestions, showSuggestions } from './suggestions.ts';
import { byId, el, showError } from '../shared/dom.ts';

type Health = { skalet: string; name: string };
type Status = { name: string; lan: boolean; door: string | null; suggestions: boolean };

function renderNetwork(status: Status) {
  const box = byId('network');
  const toggle = el('input', { type: 'checkbox', id: 'lan' });
  toggle.checked = status.lan;
  toggle.addEventListener('change', () => {
    toggle.disabled = true;
    api<Status>('/api/settings', { lan: toggle.checked }).then((changed) => {
      renderNetwork(changed);
      void renderApps(byId('apps')).catch(showError);
    }, (error: unknown) => {
      showError(error);
      toggle.checked = !toggle.checked;
      toggle.disabled = false;
    });
  });
  const label = el('label', { for: 'lan' }, 'Let devices on this network open guest apps');
  const door = status.door
    ? el('p', {}, 'Guests open ', el('a', { href: status.door }, status.door), '.')
    : el('p', { class: 'muted' }, 'Only this device reaches Skalet.');
  box.replaceChildren(el('div', { class: 'row' }, toggle, label), door);
}

async function start() {
  const [health, status] = await Promise.all([api<Health>('/api/health'), api<Status>('/api/settings')]);
  byId('name').textContent = health.name;
  byId('version').textContent = 'Skalet ' + health.skalet;
  document.title = health.name;
  renderNetwork(status);
  // Checking the harnesses runs their programs: the apps don't wait for it.
  void renderHarnesses(byId('harnesses')).catch(showError);
  await renderApps(byId('apps'));
  let suggesting = status.suggestions;
  const refresh = () => {
    void renderApps(byId('apps')).catch(showError);
    if (suggesting) void showSuggestions(refresh).catch(showError);
  };
  sessionsButton((on) => {
    suggesting = on;
    if (on) void showSuggestions(refresh).catch(showError);
    else hideSuggestions();
  });
  // Opening an app shows what to do with it, when suggestions are on.
  document.addEventListener('skalet:opened', (event) => {
    if (suggesting && event instanceof CustomEvent && typeof event.detail === 'string') {
      void showSuggestions(refresh, event.detail).catch(showError);
    }
  });
  if (suggesting) await showSuggestions(refresh);
}

start().catch(showError);

// The sessions behind the launcher's top-right button: one for Skalet and one for each app, each with its thread of
// what happened. Its footer turns on the suggestions at the bottom of the page.
import { api } from '../shared/api.ts';
import { byId, el, showError } from '../shared/dom.ts';

type Entry = { at: string; kind: string; text: string };
type Session = { id: string; title: string; updated: string; entries: Entry[] };
type Status = { suggestions: boolean };

const time = (at: string) => new Date(at).toLocaleString(undefined, { dateStyle: 'short', timeStyle: 'short' });

function thread(panel: HTMLElement, session: Session, back: () => void) {
  const entries = session.entries.length
    ? el('ol', { class: 'thread' }, ...session.entries.map((entry) => el('li', {},
      el('span', { class: 'badge ' + entry.kind }, entry.kind), ' ', entry.text, ' ', el('time', { datetime: entry.at }, time(entry.at)))))
    : el('p', { class: 'muted' }, 'Nothing has happened here yet.');
  const backButton = el('button', {}, '← All sessions');
  backButton.addEventListener('click', back);
  panel.replaceChildren(el('div', { class: 'row' }, backButton), el('h2', {}, session.title), entries);
  backButton.focus();
}

async function list(panel: HTMLElement, onSuggestions: (on: boolean) => void) {
  const [{ sessions }, status] = await Promise.all([
    api<{ sessions: Session[] }>('/api/sessions'), api<Status>('/api/settings')]);
  const items = sessions.length
    ? el('ul', { class: 'sessions' }, ...sessions.map((session) => {
      const open = el('button', { class: 'session' }, el('strong', {}, session.title || session.id),
        el('small', { class: 'muted' }, (session.entries.at(-1)?.text ?? '') + ' · ' + time(session.updated)));
      open.addEventListener('click', () => thread(panel, session, () => void list(panel, onSuggestions).catch(showError)));
      return el('li', {}, open);
    }))
    : el('p', { class: 'muted' }, 'No sessions yet.');
  const toggle = el('input', { type: 'checkbox', id: 'suggestions-on' });
  toggle.checked = status.suggestions;
  toggle.addEventListener('change', () => {
    api<Status>('/api/settings', { suggestions: toggle.checked }).then((changed) => onSuggestions(changed.suggestions), showError);
  });
  panel.replaceChildren(el('h2', {}, 'Sessions'), items,
    el('div', { class: 'row footer' }, toggle, el('label', { for: 'suggestions-on' }, 'Show suggestions at the bottom')));
}

/** Wires the button: one click opens the panel, another click, Escape or a click outside closes it. */
export function sessionsButton(onSuggestions: (on: boolean) => void) {
  const button = byId('sessions-button');
  const panel = byId('sessions');
  const close = () => {
    panel.hidden = true;
    button.setAttribute('aria-expanded', 'false');
  };
  button.addEventListener('click', () => {
    if (!panel.hidden) {
      close();
      return;
    }
    panel.hidden = false;
    button.setAttribute('aria-expanded', 'true');
    list(panel, onSuggestions).then(() => panel.querySelector('button')?.focus(), showError);
  });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !panel.hidden) {
      close();
      button.focus();
    }
  });
  // The path is taken when the click is dispatched: opening a thread replaces the button clicked, which then is in the
  // panel no longer.
  document.addEventListener('click', (event) => {
    const path = event.composedPath();
    if (!panel.hidden && !path.includes(panel) && !path.includes(button)) close();
  });
}

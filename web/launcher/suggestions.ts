// Suggestions in the sidebar, when the owner has turned them on: what Skalet's state suggests now, or for the app in
// front. Each may carry an action the launcher takes with one click, and each can be put aside.
import { api } from '../shared/api.ts';
import { dialogById, el, showError } from '../shared/dom.ts';

/** One click: one of the launcher's dialogs opened, or a call to the launcher's own API. */
type Action = { label: string; open: string } | { label: string; method: string; path: string; body?: unknown };
type Suggestion = { id: string; text: string; action?: Action };

/** Where the suggestions show: the sidebar holds it over its suggested messages (sidebar.ts). */
export const suggestionsBox = el('section', { class: 'side-suggestions', 'aria-label': 'Suggestions' });
suggestionsBox.hidden = true;

const dismissed = new Set<string>();
/** The app in front, whose suggestions show again when they change: '' for Skalet's own and every app's. */
let front = '';
/** The latest request, whose answer alone shows, whatever order the answers come in. */
let asked = 0;

export async function showSuggestions(changed: () => void, app = front) {
  front = app;
  const request = ++asked;
  const { suggestions } = await api<{ suggestions: Suggestion[] }>(
    '/api/suggestions' + (app ? '?app=' + encodeURIComponent(app) : ''),
  );
  if (request !== asked) return;
  const shown = suggestions.filter((suggestion) => !dismissed.has(suggestion.id));
  suggestionsBox.hidden = shown.length === 0;
  suggestionsBox.replaceChildren(
    ...shown.map((suggestion) => {
      const item = el('div', { class: 'suggestion' }, el('span', {}, suggestion.text));
      const action = suggestion.action;
      if (action) {
        const run = el('button', { class: 'primary' }, action.label);
        run.addEventListener('click', () => {
          if ('open' in action) {
            dialogById(action.open).showModal();
            return;
          }
          run.disabled = true;
          api(action.path, action.body ?? {}, action.method).then(
            () => {
              dismissed.add(suggestion.id);
              changed();
            },
            (error: unknown) => {
              showError(error);
              run.disabled = false;
            },
          );
        });
        item.append(run);
      }
      const aside = el('button', { 'aria-label': 'Put this suggestion aside' }, '×');
      aside.addEventListener('click', () => {
        dismissed.add(suggestion.id);
        item.remove();
        suggestionsBox.hidden = suggestionsBox.childElementCount === 0;
      });
      item.append(aside);
      return item;
    }),
  );
}

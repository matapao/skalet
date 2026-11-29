// Suggestions at the bottom of the launcher, when the owner has turned them on: what Skalet's state suggests now, or
// for the app just opened. Each may carry an action the launcher takes with one click, and each can be put aside.
import { api } from '../shared/api.ts';
import { byId, dialogById, el, showError } from '../shared/dom.ts';

/** One click: one of the launcher's dialogs opened, or a call to the launcher's own API. */
type Action = { label: string; open: string } | { label: string; method: string; path: string; body?: unknown };
type Suggestion = { id: string; text: string; action?: Action };

const dismissed = new Set<string>();

export async function showSuggestions(changed: () => void, app = '') {
  const bar = byId('suggestions');
  const { suggestions } = await api<{ suggestions: Suggestion[] }>(
    '/api/suggestions' + (app ? '?app=' + encodeURIComponent(app) : ''),
  );
  const shown = suggestions.filter((suggestion) => !dismissed.has(suggestion.id));
  bar.hidden = shown.length === 0;
  bar.replaceChildren(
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
        bar.hidden = bar.childElementCount === 0;
      });
      item.append(aside);
      return item;
    }),
  );
}

export function hideSuggestions() {
  const bar = byId('suggestions');
  bar.hidden = true;
  bar.replaceChildren();
}

// The workspace's window setups in the launcher's bar (workspace-pages.ts; setups.ts): a quiet dot for each, the one shown
// filled, and its name beside them. A dot shows its setup; the name opens Setups, the launcher's own dialog, where each
// is renamed, moved up or down, or removed (but the last), and new ones are added, single or multi. Switching is also
// a swipe, Cmd/Ctrl+Shift+[ and ], and Cmd/Ctrl and a setup's number (browser-layout.ts).
import { el } from '../shared/dom.ts';
import { canAdd, moveBy, NO_SETUPS, type SetupAction, type SetupsView } from './setups.ts';

const KIND_NAMES = { single: 'One app at a time', multi: 'Apps side by side' } as const;
/** The key a setup's number goes with: Cmd on a Mac, Ctrl elsewhere (browser-layout.ts). */
const KEY = /Mac/.test(navigator.userAgent) ? '⌘' : 'Ctrl+';

type SetupsBar = {
  /** The dots and the name, to sit in the bar. */
  element: HTMLElement;
  draw(setups: SetupsView): void;
};

export function setupsBar(ask: (action: SetupAction) => void): SetupsBar {
  const dots = el('div', { class: 'setup-dots' });
  const name = el('button', { id: 'setups-edit', class: 'setup-name', type: 'button', title: 'Edit setups' });
  const element = el('div', { class: 'setups', role: 'group', 'aria-label': 'Setups' }, dots, name);
  element.hidden = true;
  const rows = el('ol', { class: 'setup-rows' });
  const addSingle = el('button', { type: 'button' }, 'Add one app at a time');
  const addMulti = el('button', { type: 'button' }, 'Add apps side by side');
  const close = el('button', { class: 'round', 'aria-label': 'Close' }, '✕');
  const dialog = el(
    'dialog',
    { id: 'setups', 'aria-labelledby': 'setups-title' },
    el('form', { method: 'dialog', class: 'dialog-head' }, el('h2', { id: 'setups-title' }, 'Setups'), close),
    el(
      'div',
      { class: 'dialog-body' },
      el('p', { class: 'muted' }, `Swipe between them, or press ${KEY}1 to 9. Each keeps its own arrangement.`),
      rows,
      el('div', { class: 'row' }, addSingle, addMulti),
    ),
  );
  const position = el(
    'select',
    { 'aria-label': 'Open app bar' },
    el('option', { value: 'top' }, 'Top bar'),
    el('option', { value: 'bottom' }, 'Bottom dock'),
  );
  const startup = el('select', { 'aria-label': 'Setup at startup' });
  position.onchange = () => ask({ do: 'bar', at: position.value === 'bottom' ? 'bottom' : 'top' });
  startup.onchange = () => ask({ do: 'start', start: startup.value });
  dialog.append(el('label', {}, 'Open apps ', position), el('label', {}, 'At startup ', startup));
  document.body.append(dialog);
  addSingle.addEventListener('click', () => ask({ do: 'add', kind: 'single' }));
  addMulti.addEventListener('click', () => ask({ do: 'add', kind: 'multi' }));
  name.addEventListener('click', () => {
    if (!dialog.open) dialog.showModal();
  });
  let current = NO_SETUPS;

  function row(setup: SetupsView['list'][number], index: number): HTMLElement {
    const input = el('input', {
      type: 'text',
      value: setup.name,
      maxlength: '32',
      'aria-label': 'Name of setup ' + String(index + 1),
    });
    input.addEventListener('change', () => {
      const text = input.value.trim();
      if (text && text !== setup.name) ask({ do: 'rename', setup: setup.id, name: text });
      else input.value = setup.name;
    });
    const button = (label: string, action: SetupAction | undefined, title: string) => {
      const node = el('button', { type: 'button', class: 'round', 'aria-label': title, title }, label);
      node.disabled = action === undefined;
      if (action) node.addEventListener('click', () => ask(action));
      return node;
    };
    return el(
      'li',
      { class: setup.id === current.current ? 'setup-row shown' : 'setup-row' },
      el('span', { class: 'setup-number' }, KEY + String(index + 1)),
      el('span', { class: 'setup-field' }, input, el('small', { class: 'muted' }, KIND_NAMES[setup.kind])),
      button('↑', moveBy(current, setup.id, -1), 'Move up'),
      button('↓', moveBy(current, setup.id, 1), 'Move down'),
      button('−', current.list.length > 1 ? { do: 'remove', setup: setup.id } : undefined, 'Remove ' + setup.name),
    );
  }

  function draw(setups: SetupsView) {
    current = setups;
    element.hidden = setups.list.length === 0;
    dots.replaceChildren(
      ...setups.list.map((setup, index) => {
        const shown = setup.id === setups.current;
        const dot = el('button', {
          type: 'button',
          class: 'setup-dot',
          'aria-label': `${setup.name} (${KEY}${String(index + 1)})`,
          title: setup.name,
          'aria-pressed': shown ? 'true' : 'false',
        });
        dot.addEventListener('click', () => ask({ do: 'show', setup: setup.id }));
        return dot;
      }),
    );
    position.value = setups.bar;
    startup.replaceChildren(
      el('option', { value: 'last' }, 'Last setup'),
      ...setups.list.map((s) => el('option', { value: s.id }, s.name)),
    );
    startup.value = setups.start;
    name.textContent = setups.list.find((setup) => setup.id === setups.current)?.name ?? '';
    // A row being typed in keeps its text: the list is drawn again only when nothing in it has the focus.
    if (!rows.contains(document.activeElement)) rows.replaceChildren(...setups.list.map(row));
    addSingle.disabled = !canAdd(setups);
    addMulti.disabled = !canAdd(setups);
  }

  return { element, draw };
}

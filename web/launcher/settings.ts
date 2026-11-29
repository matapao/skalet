// The settings, behind the top bar's gear: the network for guests, the runtimes' sign-ins, the inference endpoints
// and which of their models each app's runtimes may use, the suggestions, and which Skalet this is. Everything that
// isn't an app lives here, out of the way of the apps.
import { api } from '../shared/api.ts';
import { byId, dialogById, el, showError } from '../shared/dom.ts';
import { connectAnother } from './desktop.ts';
import { renderInference } from './inference.ts';
import { renderRuntimes } from './runtimes.ts';

export type Status = { name: string; lan: boolean; door: string | null; suggestions: boolean };

function group(title: string, ...children: (Node | string | null)[]) {
  return el('section', { class: 'group' }, el('h3', {}, title), ...children);
}

/** A switch that saves one setting at once. It keeps its focus, and turns back when the save fails. */
function toggle(id: string, label: string, on: boolean, save: (on: boolean) => Promise<unknown>) {
  const input = el('input', { type: 'checkbox', id, role: 'switch' });
  input.checked = on;
  input.addEventListener('change', () => {
    const wanted = input.checked;
    save(wanted).catch((error: unknown) => {
      showError(error);
      input.checked = !wanted;
    });
  });
  return el('label', { class: 'switch', for: id }, el('span', {}, label), input);
}

function doorLine(status: Status) {
  return status.door
    ? el(
        'p',
        { class: 'muted' },
        'Guests open ',
        el('a', { href: status.door, target: '_blank', rel: 'noopener' }, status.door),
        '.',
      )
    : el('p', { class: 'muted' }, 'Only this device reaches Skalet.');
}

/** In the desktop app: another Skalet, on another computer, opened in a window of its own over SSH, with the key the
 *  person has for that computer. */
function another(connect: (destination: string) => void) {
  const input = el('input', {
    type: 'text',
    id: 'another-skalet',
    placeholder: 'user@host',
    autocomplete: 'off',
    spellcheck: 'false',
  });
  const form = el(
    'form',
    { class: 'another' },
    el('label', { for: 'another-skalet' }, 'Its computer, as SSH reaches it:'),
    input,
    el('button', { type: 'submit' }, 'Connect'),
  );
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    const destination = input.value.trim();
    if (destination) connect(destination);
  });
  return group(
    'Another Skalet',
    el('p', { class: 'muted' }, 'A Skalet on another computer opens in a window of its own, through SSH and your key.'),
    form,
  );
}

/** Wires the gear. changed runs once a setting the page shows has changed. */
export function settings(version: () => string, changed: (status: Status) => void) {
  const dialog = dialogById('settings');
  const body = byId('settings-body');
  const runtimes = el('div', {}, el('p', { class: 'muted' }, 'Looking for them…'));
  const inference = el('div', {}, el('p', { class: 'muted' }, 'Reading them…'));
  const connect = connectAnother();

  async function fill() {
    const status = await api<Status>('/api/settings');
    let door = doorLine(status);
    const save = async (update: Partial<Status>) => {
      const saved = await api<Status>('/api/settings', update);
      const line = doorLine(saved);
      door.replaceWith(line);
      door = line;
      changed(saved);
    };
    body.replaceChildren(
      group(
        'This network',
        toggle('lan', 'Let devices on this network open guest apps', status.lan, (lan) => save({ lan })),
        door,
      ),
      group(
        'Runtimes',
        el(
          'p',
          { class: 'muted' },
          'Claude Code and Codex run agents for the apps that ask for them. Sign in to each once, here.',
        ),
        runtimes,
      ),
      group('Inference', inference),
      group(
        'Suggestions',
        toggle('suggestions-on', 'Show suggestions at the bottom', status.suggestions, (suggestions) =>
          save({ suggestions }),
        ),
      ),
      ...(connect ? [another(connect)] : []),
      group('About', el('p', { class: 'muted' }, status.name + ' · ' + version())),
    );
  }

  byId('settings-button').addEventListener('click', () => {
    dialog.showModal();
    fill().catch(showError);
    renderRuntimes(runtimes).catch(showError);
    renderInference(inference).catch(showError);
  });
}

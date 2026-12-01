// In the desktop app: another Skalet, on another computer, opened in a window of its own over SSH, with the key the
// person has for that computer. Only the full variant's entry carries it.
import { el } from '../../shared/dom.ts';
import { group } from '../controls.ts';
import { connectAnother } from '../desktop.ts';
import type { LauncherPart } from '../parts.ts';

export function another(): LauncherPart {
  return {
    settings: () => {
      const connect = connectAnother();
      if (!connect) return null;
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
        el(
          'p',
          { class: 'muted' },
          'A Skalet on another computer opens in a window of its own, through SSH and your key.',
        ),
        form,
      );
    },
  };
}

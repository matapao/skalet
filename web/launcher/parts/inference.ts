// The inference part in the launcher: its section of the settings, the endpoints and which of their models each app's
// runtimes may use (../inference.ts). Only the full variant's entry carries it.
import { el, showError } from '../../shared/dom.ts';
import { group } from '../controls.ts';
import { renderInference } from '../inference.ts';
import type { LauncherPart } from '../parts.ts';

export function inference(): LauncherPart {
  return {
    settings: () => {
      const container = el('div', {}, el('p', { class: 'muted' }, 'Reading them…'));
      renderInference(container).catch(showError);
      return group('Inference', container);
    },
  };
}

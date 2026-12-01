// Which Skalet this is, by its name and version, at the end of the settings. Only the full variant's entry carries
// it: the first's settings are the runtimes and the suggestions alone.
import { el } from '../../shared/dom.ts';
import { group } from '../controls.ts';
import type { LauncherPart } from '../parts.ts';

export function about(): LauncherPart {
  return {
    settings: ({ status, version }) => group('About', el('p', { class: 'muted' }, status.name + ' · ' + version)),
  };
}

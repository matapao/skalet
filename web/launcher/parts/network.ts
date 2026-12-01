// The network part in the launcher: its switch and the door's address in the settings, its words in Skalet's thread,
// and an app's guests' address in its menu. Only the full variant's entry carries it.
import { el } from '../../shared/dom.ts';
import { group, toggle } from '../controls.ts';
import type { LauncherPart, Status } from '../parts.ts';

const doorOf = (status: Status) => (typeof status.door === 'string' ? status.door : null);

function doorLine(status: Status) {
  const door = doorOf(status);
  return door
    ? el('p', { class: 'muted' }, 'Guests open ', el('a', { href: door, target: '_blank', rel: 'noopener' }, door), '.')
    : el('p', { class: 'muted' }, 'Only this device reaches Skalet.');
}

/** The part; its section keeps the door's line, which a save draws again. */
export function network(): LauncherPart {
  let line: HTMLElement | null = null;
  return {
    settings: ({ status, save }) => {
      line = doorLine(status);
      return group(
        'This network',
        toggle('lan', 'Let devices on this network open guest apps', status.lan === true, (lan) => save({ lan })),
        line,
      );
    },
    saved: (status) => {
      const next = doorLine(status);
      line?.replaceWith(next);
      line = next;
    },
    asks: (status) => [status.lan === true ? 'Keep guests out' : 'Let guests in'],
    appActions: (app) =>
      app.listeners
        .filter((listener) => listener.audience === 'lan' && listener.url)
        .map((listener) => ({
          label: 'Copy the guests’ address',
          run: () => navigator.clipboard.writeText(listener.url ?? ''),
        })),
  };
}

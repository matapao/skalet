import { showError } from '../../shared/dom.ts';
import type { LauncherPart } from '../parts.ts';
export function network(): LauncherPart {
  return {
    settings: (panel, save) => {
      const input = panel.querySelector<HTMLInputElement>('#lan')!;
      const guests = panel.querySelector<HTMLElement>('[data-guests]')!;
      const local = panel.querySelector<HTMLElement>('[data-local]')!;
      input.onchange = async () => {
        input.disabled = true;
        try {
          const status = await save({ lan: input.checked });
          const door = typeof status.door === 'string' ? status.door : '';
          input.checked = status.lan === true;
          guests.hidden = !door;
          local.hidden = !!door;
          const link = guests.querySelector('a')!;
          link.href = door;
          link.textContent = door;
        } catch (err) {
          input.checked = !input.checked;
          showError(err);
        } finally {
          input.disabled = false;
        }
      };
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

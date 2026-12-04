import { api } from '../shared/api.ts';
import { byId, dialogById, showError } from '../shared/dom.ts';
import { connectors } from './connectors.ts';
import { fragment } from './fragments.ts';
import { installWorkspace } from './install.ts';
import type { LauncherPart, Status } from './parts.ts';
import { renderRuntimes } from './runtimes.ts';

export function settings(changed: (status: Status) => void, parts: LauncherPart[] = []) {
  const dialog = dialogById('settings');
  const body = byId('settings-body');
  let generation = 0;
  async function fill() {
    const id = ++generation;
    const { content } = await fragment('/api/launcher/settings');
    if (id !== generation || !dialog.open) return;
    const save = async (update: Record<string, unknown>) => {
      const saved = await api<Status>('/api/settings', update);
      changed(saved);
      return saved;
    };
    installWorkspace(content.querySelector<HTMLElement>('[data-install]')!);
    connectors(content);
    const runtimes = content.querySelector<HTMLElement>('[data-runtimes]')!;
    for (const input of content.querySelectorAll<HTMLInputElement>('[data-suggestion]')) {
      input.onchange = async () => {
        input.disabled = true;
        const app = input.dataset.suggestion;
        try {
          await save({ suggestions: app ? { app, on: input.checked } : { skalet: input.checked } });
        } catch (err) {
          input.checked = !input.checked;
          showError(err);
        } finally {
          input.disabled = false;
        }
      };
    }
    for (const part of parts) part.settings?.(content, save);
    body.replaceChildren(content);
    await renderRuntimes(runtimes);
  }
  byId('settings-button').onclick = () => {
    dialog.showModal();
    void fill().catch(showError);
  };
}

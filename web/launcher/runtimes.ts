import { api } from '../shared/api.ts';
import { showError } from '../shared/dom.ts';
import { fragment } from './fragments.ts';

export async function renderRuntimes(box: HTMLElement) {
  box.replaceChildren((await fragment('/api/runtimes')).content);
  const versions = new Map<string, number>();
  function poll(row: HTMLElement) {
    const id = row.dataset.runtime!;
    const token = (versions.get(id) ?? 0) + 1;
    versions.set(id, token);
    if (row.hasAttribute('data-poll'))
      window.setTimeout(() => {
        if (row.closest('dialog[open]') && versions.get(id) === token) void refresh(row).catch(showError);
      }, 2000);
  }
  async function refresh(row: HTMLElement) {
    const id = row.dataset.runtime!;
    const ticket = (versions.get(id) ?? 0) + 1;
    versions.set(id, ticket);
    const { content } = await fragment('/api/runtimes/' + encodeURIComponent(id));
    const next = content.querySelector<HTMLElement>('[data-runtime]')!;
    if (!row.isConnected || versions.get(id) !== ticket) return;
    if (row.isEqualNode(next)) {
      poll(row);
      return;
    }
    row.replaceWith(next);
    poll(next);
  }
  async function run(control: HTMLElement, button: HTMLButtonElement) {
    const row = control.closest<HTMLElement>('[data-runtime]')!;
    const id = row.dataset.runtime!;
    versions.set(id, (versions.get(id) ?? 0) + 1);
    const base = '/api/runtimes/' + encodeURIComponent(id);
    const input = control.querySelector('input');
    button.disabled = true;
    try {
      switch (control.dataset.command) {
        case 'program':
        case 'reset':
          await api(base + '/program', { program: input?.value.trim() ?? null }, 'PUT');
          break;
        case 'code':
          await api(base + '/sign-in/code', { code: input?.value });
          break;
        case 'cancel':
          await api(base + '/sign-in', undefined, 'DELETE');
          break;
        case 'install':
          await api(base + '/install', {});
          break;
        default:
          await api(base + '/sign-in', { elsewhere: control.dataset.command === 'elsewhere' });
      }
      await refresh(row);
    } catch (err) {
      showError(err);
      poll(row);
    } finally {
      button.disabled = false;
    }
  }
  box.onclick = (e) => {
    if (e.target instanceof HTMLButtonElement && e.target.dataset.command) void run(e.target, e.target);
  };
  box.onsubmit = (e) => {
    e.preventDefault();
    if (e.target instanceof HTMLFormElement) void run(e.target, e.target.querySelector('button')!);
  };
  box.querySelectorAll<HTMLElement>('[data-runtime]').forEach(poll);
}

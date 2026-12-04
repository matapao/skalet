import { api } from '../shared/api.ts';
import { showError } from '../shared/dom.ts';
import { fragment } from './fragments.ts';

export async function renderInference(container: HTMLElement) {
  const refresh = async () => container.replaceChildren((await fragment('/api/inference')).content);
  const run = async (button: HTMLButtonElement, action: () => Promise<unknown>) => {
    button.disabled = true;
    try {
      await action();
      await refresh();
    } catch (err) {
      showError(err);
    } finally {
      button.disabled = false;
    }
  };
  container.onclick = (e) => {
    const btn = e.target;
    if (!(btn instanceof HTMLButtonElement) || !btn.dataset.command) return;
    const row = btn.closest<HTMLElement>('[data-endpoint]')!;
    const path = '/api/inference/endpoints/' + encodeURIComponent(row.dataset.endpoint!);
    const key = row.querySelector('input')!;
    switch (btn.dataset.command) {
      case 'check':
        void run(btn, () => api(path + '/check', {}));
        break;
      case 'remove':
        if (confirm('Remove ' + row.dataset.name + '? Apps whose runtimes use its models go back to their own.'))
          void run(btn, () => api(path, undefined, 'DELETE'));
        break;
      default: {
        const value = btn.dataset.command === 'clear' ? '' : key.value;
        if (!value && btn.dataset.command === 'key') return;
        key.value = '';
        void run(btn, () => api(path, { key: value }, 'PUT'));
      }
    }
  };
  container.onsubmit = (e) => {
    e.preventDefault();
    const form = e.target;
    if (!(form instanceof HTMLFormElement)) return;
    const btn = form.querySelector('button')!;
    if (form.hasAttribute('data-add')) {
      const data = new FormData(form);
      const value = (name: string) => {
        const field = data.get(name);
        return typeof field === 'string' ? field : '';
      };
      const key = value('key');
      (form.elements.namedItem('key') as HTMLInputElement).value = '';
      void run(btn, () =>
        api('/api/inference/endpoints', {
          name: value('name').trim(),
          url: value('url').trim(),
          ...(key ? { key } : {}),
        }),
      );
      return;
    }
    const choices = Array.from(form.querySelectorAll<HTMLElement>('fieldset'), (field) => {
      const values = Array.from(field.querySelectorAll<HTMLInputElement>('input:checked'), (i) => i.value);
      const fallback = field.querySelector('select')?.value;
      return [
        field.dataset.runtime,
        {
          allowed: values.map((v) => JSON.parse(v) as unknown),
          default: fallback && values.includes(fallback) ? (JSON.parse(fallback) as unknown) : null,
        },
      ];
    });
    void run(btn, () =>
      api(
        '/api/inference/apps/' + encodeURIComponent(form.dataset.app!),
        { runtimes: Object.fromEntries(choices) },
        'PUT',
      ),
    );
  };
  await refresh();
}

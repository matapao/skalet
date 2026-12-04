import { api } from '../shared/api.ts';
import { dialogById } from '../shared/dom.ts';
import { fragment } from './fragments.ts';

export function doorPanel(button: HTMLButtonElement) {
  const dialog = dialogById('door');
  const status = dialog.querySelector('[role=status]')!;
  let entry = '',
    generation = 0,
    timer = 0;
  async function refresh() {
    const id = ++generation;
    clearTimeout(timer);
    if (document.hidden) return;
    const value = (name: string) => dialog.querySelector<HTMLSelectElement>('select[name="' + name + '"]')?.value ?? '';
    const preview = dialog.querySelector<HTMLElement>('[data-decision]:not(:disabled)')?.dataset;
    const seen = preview ? preview.id + '.' + preview.digest : '';
    const q = dialog.open
      ? new URLSearchParams({ entry, seen, app: value('app'), direction: value('direction') })
      : 'badge=1';
    try {
      const { content, headers } = await fragment('/api/launcher/door?' + String(q));
      if (id !== generation) return;
      const n = Number(headers.get('X-Skalet-Pending'));
      button.textContent = n ? 'Door (' + String(n) + ')' : 'Door';
      for (const next of content.querySelectorAll<HTMLElement>('[data-slot]')) {
        const old = dialog.querySelector('[data-slot="' + next.dataset.slot + '"]');
        if (old && !old.isEqualNode(next)) {
          const focus = document.activeElement;
          const selector =
            focus instanceof HTMLButtonElement && focus.dataset.entry
              ? '[data-entry="' + CSS.escape(focus.dataset.entry) + '"]'
              : 'select';
          const restore = old.contains(focus);
          old.replaceWith(next);
          if (restore)
            (next.querySelector<HTMLElement>(selector) ?? dialog.querySelector<HTMLElement>('button'))?.focus();
        }
      }
    } catch (err) {
      if (id === generation && dialog.open)
        status.textContent = err instanceof Error ? err.message : 'Door unavailable.';
    } finally {
      if (id === generation && !document.hidden) timer = window.setTimeout(() => void refresh(), 3000);
    }
  }
  dialog.addEventListener('click', (event) => {
    const target = event.target;
    if (!(target instanceof HTMLButtonElement)) return;
    const verdict = target.dataset.held;
    if (verdict) {
      // A call the owner's own rule held: approved, it goes once; an uncertain one ends on their word, sending nothing.
      generation++;
      clearTimeout(timer);
      for (const control of dialog.querySelectorAll<HTMLButtonElement>('[data-held]')) control.disabled = true;
      const settle = verdict === 'arrived' || verdict === 'lost';
      void api(settle ? '/api/held/settle' : '/api/held/decision', {
        id: target.dataset.id,
        ...(settle ? { arrived: verdict === 'arrived' } : { approve: verdict === 'approve' }),
      })
        .catch((err: Error) => {
          status.textContent = err.message;
        })
        .finally(() => void refresh());
      return;
    }
    if (target.dataset.entry) {
      entry = target.dataset.entry;
      void refresh();
    }
    if (!target.dataset.decision) return;
    generation++;
    clearTimeout(timer);
    dialog.querySelector<HTMLButtonElement>('[data-entry="' + CSS.escape(target.dataset.id!) + '"]')?.focus();
    for (const control of dialog.querySelectorAll<HTMLButtonElement>('[data-decision]')) control.disabled = true;
    void api('/api/door/' + encodeURIComponent(target.dataset.id!) + '/decision', {
      digest: target.dataset.digest,
      allow: target.dataset.decision === 'allow',
    })
      .then(
        () => {
          if (entry === target.dataset.id) entry = '';
        },
        (err: Error) => {
          status.textContent = err.message;
        },
      )
      .finally(() => void refresh());
  });
  button.onclick = () => {
    dialog.showModal();
    status.textContent = '';
    void refresh();
  };
  dialog.onchange = () => {
    entry = '';
    void refresh();
  };
  dialog.onclose = () => {
    entry = '';
    dialog.querySelector('[data-slot="detail"]')?.replaceChildren();
    void refresh();
  };
  document.addEventListener('visibilitychange', () => void refresh());
  window.addEventListener('pagehide', () => {
    generation++;
    clearTimeout(timer);
  });
  void refresh();
}

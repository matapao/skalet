// The page that finishes Skalet's install (finish-page.ts), shown by this preload alone: the page runs no script. It
// shows each view the shell sends (finish.ts's View) in the page's own elements, by their text only, never as HTML,
// and sends the person's answer back: install (Install, Try again) or not-now. Nothing else crosses, and the shell
// checks what does. A sandboxed preload is a CommonJS script, whose require gives Electron's renderer modules only.
{
  const { ipcRenderer } = require('electron') as typeof import('electron');
  type Step = { label?: unknown; done?: unknown };
  type Shown = { state?: unknown; title?: unknown; text?: unknown; later?: unknown; steps?: unknown; reason?: unknown };
  const text = (value: unknown) => (typeof value === 'string' ? value : '');
  const set = (id: string, value: unknown) => {
    const element = document.getElementById(id);
    if (element) element.textContent = text(value);
  };
  const show = (view: Shown & { detail?: unknown }) => {
    const state = text(view.state);
    if (!['ask', 'waiting', 'progress', 'failed'].includes(state)) return;
    document.body.dataset.state = state;
    set('title', view.title);
    document.title = text(view.title) || 'Skalet';
    if (state === 'ask') {
      set('text', view.text);
      set('later', view.later);
      document.getElementById('install')?.focus();
    }
    if (state === 'waiting') set('waiting', view.text);
    if (state === 'progress') {
      const list = document.getElementById('steps');
      const steps = Array.isArray(view.steps) ? (view.steps as Step[]) : [];
      list?.replaceChildren(
        ...steps.map((step) => {
          const item = document.createElement('li');
          item.textContent = text(step.label);
          item.dataset.done = step.done === true ? 'true' : 'false';
          return item;
        }),
      );
    }
    if (state === 'failed') {
      set('reason', view.reason);
      set('detail', view.detail);
      const details = document.getElementById('details');
      if (details) details.hidden = text(view.detail) === '';
      document.getElementById('retry')?.focus();
    }
  };
  let latest: Shown | undefined;
  ipcRenderer.on('finish:view', (_event, view: Shown) => {
    latest = view;
    if (document.readyState !== 'loading') show(view);
  });
  window.addEventListener('DOMContentLoaded', () => {
    const answers: Record<string, string> = {
      install: 'install',
      retry: 'install',
      'not-now': 'not-now',
      'failed-not-now': 'not-now',
    };
    for (const [id, answer] of Object.entries(answers))
      document.getElementById(id)?.addEventListener('click', () => ipcRenderer.send('finish:answer', answer));
    if (latest) show(latest);
    ipcRenderer.send('finish:ready');
  });
}

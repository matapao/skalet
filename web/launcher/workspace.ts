// A sidebar and a composer, as Vindu's workspace makes them (mountWorkspace in its renderer): the same parts, the same
// handle and the same behaviour, in plain DOM. A header with back and a title; a list of tasks, or a thread; a composer
// with its context, a box that grows with its text, Enter to send and Shift+Enter for a new line, and a row of tools.
// Skalet can take Vindu's own once it depends on it.
import { el } from '../shared/dom.ts';

type WorkspaceTask = { id: string; title: string; status?: string };
export type WorkspaceMessage = {
  id: string;
  role: 'user' | 'assistant' | 'note';
  text: string;
  detail?: string;
  link?: Link;
};
type Link = { href: string; label: string };

export type WorkspaceOptions = {
  labels?: { activity?: string; back?: string; message?: string; send?: string };
  onSelectTask?: (id: string) => void;
  onBack?: () => void;
  /** The host clears the draft once the message is taken. */
  onSend?: (draft: string) => Promise<void>;
};

export type WorkspaceHandle = {
  header: HTMLElement;
  tools: HTMLElement;
  input: HTMLTextAreaElement;
  setTasks(tasks: readonly WorkspaceTask[]): void;
  showThread(title: string | null): void;
  setMessages(messages: readonly WorkspaceMessage[]): void;
  setDraft(value: string): void;
  setComposer(shown: boolean): void;
};

/** The longest the message box grows before it scrolls, as Vindu's. */
const INPUT_MAX_PX = 168;

/** Mounts a sidebar and its composer into an aside. */
export function mountWorkspace(aside: HTMLElement, options: WorkspaceOptions = {}): WorkspaceHandle {
  const labels = options.labels ?? {};
  const activity = labels.activity ?? 'Activity';
  const back = el(
    'button',
    { type: 'button', class: 'side-back', 'aria-label': labels.back ?? 'Back to ' + activity },
    '‹',
  );
  const title = el('h2', { class: 'side-title' }, activity);
  const header = el('header', { class: 'side-head' }, back, title);
  const list = el('nav', { class: 'side-list', 'aria-label': activity });
  const thread = el('div', { class: 'side-thread', role: 'log', 'aria-label': 'Conversation' });
  const input = el('textarea', {
    class: 'composer-input',
    rows: '1',
    placeholder: labels.message ?? 'Message…',
    'aria-label': labels.message ?? 'Message',
    maxlength: '500',
  });
  const send = el('button', { type: 'submit', class: 'composer-send', 'aria-label': labels.send ?? 'Send' }, '↑');
  const tools = el('div', { class: 'composer-tools' }, send);
  const form = el('form', { class: 'composer', autocomplete: 'off' }, input, tools);
  back.hidden = thread.hidden = true;
  aside.replaceChildren(header, list, thread, form);

  let selected: HTMLButtonElement | undefined;
  let pending = false;
  let errorLine: HTMLElement | undefined;

  function showThread(name: string | null) {
    // What has the keyboard is hidden with the thread: the keyboard goes back to the list.
    const active = document.activeElement;
    const hiding = name === null && active !== null && (active === back || thread.contains(active));
    list.hidden = name !== null;
    thread.hidden = back.hidden = name === null;
    title.textContent = name ?? activity;
    if (hiding) (selected?.isConnected ? selected : (list.querySelector('button') ?? input)).focus();
  }
  function goBack() {
    showThread(null);
    options.onBack?.();
  }
  back.addEventListener('click', goBack);
  aside.addEventListener('keydown', (event) => {
    if (event.key !== 'Escape' || event.isComposing || event.defaultPrevented || thread.hidden) return;
    event.preventDefault();
    goBack();
  });

  function resize() {
    if (form.hidden || !input.getClientRects().length) return;
    input.style.height = 'auto';
    input.style.height = Math.min(input.scrollHeight, INPUT_MAX_PX) + 'px';
  }
  function refresh() {
    send.disabled = pending || !options.onSend || !input.value.trim();
    resize();
  }
  async function submit() {
    if (send.disabled || !options.onSend) return;
    errorLine?.remove();
    pending = true;
    refresh();
    try {
      await options.onSend(input.value);
    } catch (error) {
      errorLine ??= el('p', { class: 'composer-error', role: 'alert' });
      errorLine.textContent = error instanceof Error ? error.message : String(error);
      form.append(errorLine);
    } finally {
      pending = false;
      refresh();
    }
  }
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    void submit();
  });
  input.addEventListener('input', refresh);
  input.addEventListener('keydown', (event) => {
    if (event.key !== 'Enter' || event.shiftKey || event.isComposing || event.defaultPrevented) return;
    event.preventDefault();
    form.requestSubmit();
  });
  refresh();

  return {
    header,
    tools,
    input,
    showThread,
    setTasks(tasks) {
      list.replaceChildren(
        ...tasks.map((task) => {
          const button = el(
            'button',
            { type: 'button', class: 'side-task' },
            el('span', {}, task.title),
            task.status ? el('small', {}, task.status) : null,
          );
          button.addEventListener('click', () => {
            selected = button;
            showThread(task.title);
            back.focus();
            options.onSelectTask?.(task.id);
          });
          return button;
        }),
      );
    },
    setMessages(messages) {
      const atEnd = thread.scrollHeight - thread.clientHeight - thread.scrollTop < 80;
      thread.replaceChildren(
        ...messages.map((message) =>
          el(
            'div',
            { class: 'message', role: 'article', 'data-role': message.role, 'aria-label': message.role },
            message.text,
            message.detail ? el('small', {}, message.detail) : null,
            message.link
              ? el('a', { href: message.link.href, target: '_blank', rel: 'noopener' }, message.link.label)
              : null,
          ),
        ),
      );
      if (atEnd) thread.scrollTop = thread.scrollHeight;
    },
    setDraft(value) {
      input.value = value;
      refresh();
    },
    setComposer(shown) {
      form.hidden = !shown;
      refresh();
    },
  };
}

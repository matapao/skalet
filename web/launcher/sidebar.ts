// The sidebar behind the top bar's first button: Skalet's own thread, where the owner asks for things, and the session
// of every app, each with its thread of what happened. It is the sidebar and composer of workspace.ts, with what Skalet
// suggests (suggestions.ts), and the composer's tools and suggested messages: a request goes to the runtime picked
// (through Skalet's engine), its reply coming as the run goes, or to Skalet's own rules. It stays out until the owner
// opens it, and open while they work; it pops out into a window of its own (/?sidebar), beside the apps.
import { api } from '../shared/api.ts';
import { byId, el, showError } from '../shared/dom.ts';
import { viewWindow } from './view-window.ts';
import { runTurn } from './assistant.ts';
import { composerTools, RULES, type Choice } from './composer-tools.ts';
import type { LauncherPart, Status } from './parts.ts';
import { suggestionsBox } from './suggestions.ts';
import { mountWorkspace, type WorkspaceMessage } from './workspace.ts';

type Entry = { at: string; kind: string; text: string };
type Session = { id: string; title: string; updated: string; entries: Entry[] };
type Answer = { open?: string };
type App = { name: string };

/** The thread the sidebar opens on: Skalet's own. */
const SKALET = 'skalet';

/** The address of the sidebar in a window of its own. */
export const POPPED_OUT = '/?sidebar';

function time(at: string) {
  const when = new Date(at);
  const today = when.toDateString() === new Date().toDateString();
  return when.toLocaleString(undefined, today ? { timeStyle: 'short' } : { dateStyle: 'short', timeStyle: 'short' });
}

function roundButton(label: string, text: string) {
  return el('button', { class: 'round', type: 'button', 'aria-label': label, title: label }, text);
}

/** Wires the sidebar's button, or, alone, shows the sidebar as its window's whole page. changed runs after a request
 *  that may have changed the apps. */
export function sidebar(changed: () => void, parts: LauncherPart[] = [], alone = false) {
  const showView = viewWindow();
  const button = byId('sidebar-button');
  const panel = byId('sidebar');
  // The app each answer opened, by the answer, for its link.
  const opened = new Map<string, string>();
  let showing = SKALET;

  const workspace = mountWorkspace(panel, {
    labels: { activity: 'Sessions', back: 'All sessions', message: 'Ask Skalet to do something', send: 'Send' },
    onSelectTask: (id) => void show(id).catch(showError),
    onBack: () => void list().catch(showError),
    onSend: async (draft) => {
      const choice = tools.choice();
      if (choice.runtime !== RULES) {
        await ask(draft.trim(), choice);
        return;
      }
      const answer = await api<Answer>('/api/ask', { text: draft.trim() });
      workspace.setDraft('');
      if (answer.open) document.dispatchEvent(new CustomEvent('skalet:open-app', { detail: answer.open }));
      const sessions = await show(SKALET);
      const reply = sessions.find((one) => one.id === SKALET)?.entries.findLast((item) => item.kind === 'reply');
      if (answer.open && reply) {
        opened.set(reply.at, answer.open);
        await show(SKALET);
      }
      changed();
    },
  });

  workspace.input.id = 'ask';
  const tools = composerTools(workspace.tools);

  /** A request to a runtime, its reply drawn as it comes; Skalet keeps both in its thread, which is drawn after. */
  async function ask(text: string, choice: Choice) {
    workspace.setDraft('');
    const { sessions } = await api<{ sessions: Session[] }>('/api/sessions');
    const before = (sessions.find((one) => one.id === SKALET)?.entries ?? []).map(message);
    const sent: WorkspaceMessage = { id: 'sent', role: 'user', text };
    let reply: WorkspaceMessage = { id: 'reply', role: 'assistant', text: '…' };
    const draw = () => workspace.setMessages([...before, sent, reply]);
    draw();
    const kept = 'skalet.sidebar.session.' + choice.runtime;
    const session = localStorage.getItem(kept);
    let openedNow = '';
    const turn = runTurn(
      {
        runtime: choice.runtime,
        prompt: text,
        ...(choice.model ? { model: choice.model } : {}),
        ...(choice.effort ? { effort: choice.effort } : {}),
        ...(session ? { session } : {}),
      },
      {
        text: (said) => {
          reply = { ...reply, text: said };
          draw();
        },
        view: showView,
        open: (url) => {
          openedNow = url;
          document.dispatchEvent(new CustomEvent('skalet:open-app', { detail: url }));
        },
        session: (id) => localStorage.setItem(kept, id),
      },
    );
    tools.running(turn.stop);
    const end = await turn.done.finally(() => tools.running(null));
    if (end.ended === 'session-not-found') localStorage.removeItem(kept);
    const after = await show(SKALET);
    const last = after.find((one) => one.id === SKALET)?.entries.findLast((item) => item.kind === 'reply');
    if (openedNow && last) {
      opened.set(last.at, openedNow);
      await show(SKALET);
    }
    changed();
  }
  const chips = el('div', { class: 'chips', role: 'group', 'aria-label': 'Suggested messages' });
  panel.insertBefore(chips, panel.querySelector('form'));
  panel.insertBefore(suggestionsBox, chips);
  const close = () => {
    if (alone) {
      window.close();
      return;
    }
    panel.hidden = true;
    button.setAttribute('aria-expanded', 'false');
    button.focus();
  };
  const closer = roundButton('Close the sidebar', '✕');
  closer.addEventListener('click', close);
  const popOut = roundButton('Pop out into its own window', '⧉');
  popOut.addEventListener('click', () => {
    window.open(POPPED_OUT, 'skalet-sidebar', 'popup,width=420,height=760');
    close();
  });
  workspace.header.append(...(alone ? [closer] : [popOut, closer]));

  function message(item: Entry): WorkspaceMessage {
    const id = item.at + item.kind;
    if (item.kind === 'you') return { id, role: 'user', text: item.text };
    if (item.kind === 'reply') {
      const open = opened.get(item.at);
      return { id, role: 'assistant', text: item.text, ...(open ? { link: { href: open, label: 'Open it' } } : {}) };
    }
    return { id, role: 'note', text: item.text, detail: item.kind + ' · ' + time(item.at) };
  }

  /** Suggested messages, over the composer in Skalet's thread: what can be asked now. */
  async function suggest() {
    chips.replaceChildren();
    if (showing !== SKALET) return;
    const [{ apps }, status] = await Promise.all([api<{ apps: App[] }>('/api/apps'), api<Status>('/api/settings')]);
    const asks = [
      ...apps.slice(0, 2).map((app) => 'Open ' + app.name),
      ...parts.flatMap((part) => part.asks?.(status) ?? []),
      'What can you do?',
    ];
    chips.replaceChildren(
      ...asks.map((ask) => {
        const chip = el('button', { type: 'button', class: 'chip' }, ask);
        chip.addEventListener('click', () => {
          workspace.setDraft(ask);
          workspace.input.form?.requestSubmit();
        });
        return chip;
      }),
    );
  }

  async function show(id: string): Promise<Session[]> {
    const { sessions } = await api<{ sessions: Session[] }>('/api/sessions');
    showing = id;
    const session = sessions.find((one) => one.id === id);
    workspace.showThread(session?.title ?? 'Skalet');
    const entries = session?.entries ?? [];
    workspace.setMessages(
      entries.length
        ? entries.map(message)
        : [
            {
              id: 'empty',
              role: 'note',
              text: id === SKALET ? 'Ask for something below.' : 'Nothing has happened here yet.',
            },
          ],
    );
    await suggest();
    return sessions;
  }

  async function list() {
    const { sessions } = await api<{ sessions: Session[] }>('/api/sessions');
    showing = '';
    chips.replaceChildren();
    workspace.setTasks(
      sessions.map((session) => ({
        id: session.id,
        title: session.title || session.id,
        status: (session.entries.at(-1)?.text ?? '') + ' · ' + time(session.updated),
      })),
    );
  }

  const opening = () =>
    Promise.all([list().then(() => show(SKALET)), tools.load()]).then(() => workspace.input.focus(), showError);
  if (alone) {
    panel.hidden = false;
    void opening();
    return;
  }
  button.addEventListener('click', () => {
    if (!panel.hidden) {
      close();
      return;
    }
    panel.hidden = false;
    button.setAttribute('aria-expanded', 'true');
    void opening();
  });
  document.addEventListener('keydown', (event) => {
    // Escape goes back from a thread first (the workspace's own), then closes the sidebar.
    if (event.key === 'Escape' && !event.defaultPrevented && !panel.hidden && !document.querySelector('dialog[open]'))
      close();
  });
}

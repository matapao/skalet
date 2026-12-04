import { ownerFetch } from '../shared/browser.ts';
// The sidebar's requests in words: the runtimes Skalet's engine offers, and a turn on one of them, whose events come
// as the run goes (POST /api/assistant/turns, server-sent events). Stopping a turn asks the engine to cancel it.
import { readView, type TaskView } from './views.ts';
import { api } from '../shared/api.ts';

type Choice = { value: string; name: string };
export type Setting = { options: Choice[] };
export type Runtime = { id: string; name: string; ready: boolean; model?: Setting; effort?: Setting };
type TurnRequest = { runtime: string; prompt: string; model?: string; effort?: string; session?: string };
type TurnEvents = {
  text?: (text: string) => void;
  view?: (view: TaskView) => void;
  open?: (url: string) => void;
  session?: (session: string) => void;
};
type TurnEnd = { ok: boolean; text: string; error?: string; cancelled?: boolean; ended?: string };

/** The runtimes as the engine sees them, or why there are none. */
export async function runtimes(): Promise<{ runtimes: Runtime[]; problem?: string }> {
  return api<{ runtimes: Runtime[]; problem?: string }>('/api/assistant/runtimes');
}

/** One server-sent event's name and data, from its lines. */
function parse(block: string): { name: string; data: string } {
  let name = 'message';
  const data: string[] = [];
  for (const line of block.split('\n')) {
    if (line.startsWith('event:')) name = line.slice(6).trim();
    else if (line.startsWith('data:')) data.push(line.slice(5).trim());
  }
  return { name, data: data.join('\n') };
}

/** A turn: its events as they come, and its end. stop() asks the engine to cancel it. */
export function runTurn(request: TurnRequest, events: TurnEvents): { done: Promise<TurnEnd>; stop: () => void } {
  let turn = '';
  let stopped = false;
  const stop = () => {
    stopped = true;
    if (turn) void ownerFetch('/api/assistant/turns/' + turn, { method: 'DELETE' }).catch(() => undefined);
  };
  const done = (async (): Promise<TurnEnd> => {
    const response = await ownerFetch('/api/assistant/turns', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify(request),
    });
    if (!response.ok || !response.body) {
      const said = (await response.json().catch(() => ({}))) as { error?: string };
      return { ok: false, text: '', error: said.error ?? 'Skalet could not start the request.' };
    }
    const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
    let buffered = '';
    for (;;) {
      const { value, done: ended } = await reader.read();
      if (ended) break;
      const chunk = value.replaceAll('\r\n', '\n');
      buffered += chunk;
      // An event's end is in what just came, or straddles it: what came before holds none.
      let from = Math.max(0, buffered.length - chunk.length - 1);
      let at: number;
      while ((at = buffered.indexOf('\n\n', from)) >= 0) {
        const { name, data } = parse(buffered.slice(0, at));
        buffered = buffered.slice(at + 2);
        from = 0;
        const value = data ? (JSON.parse(data) as Record<string, unknown>) : {};
        if (name === 'turn' && typeof value.turn === 'string') {
          turn = value.turn;
          if (stopped) stop();
        } else if (name === 'text' && typeof value.text === 'string') events.text?.(value.text);
        else if (name === 'open' && typeof value.url === 'string') events.open?.(value.url);
        else if (name === 'view') {
          const view = readView(value);
          if (view) events.view?.(view);
        } else if (name === 'session' && typeof value.session === 'string') events.session?.(value.session);
        else if (name === 'done') return value as TurnEnd;
      }
    }
    return stopped
      ? { ok: false, text: '', cancelled: true }
      : { ok: false, text: '', error: 'The request ended without its reply.' };
  })();
  return { done, stop };
}

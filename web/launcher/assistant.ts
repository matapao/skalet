// The sidebar's requests in words: the harnesses Skalet's engine offers, and a turn on one of them, whose events come
// as the run goes (POST /api/assistant/turns, server-sent events). Stopping a turn asks the engine to cancel it.
import { api } from '../shared/api.ts';

type Choice = { value: string; name: string };
export type Setting = { currentValue: string; options: Choice[] };
export type Harness = {
  id: string;
  name: string;
  ready: boolean;
  signIn: boolean;
  detail?: string;
  model?: Setting;
  effort?: Setting;
};
export type TurnRequest = { harness: string; prompt: string; model?: string; effort?: string; session?: string };
export type TurnEvents = {
  text?: (text: string) => void;
  tool?: (tool: { tool: string; summary: string }) => void;
  open?: (url: string) => void;
  session?: (session: string) => void;
};
export type TurnEnd = { ok: boolean; text: string; error?: string; cancelled?: boolean; ended?: string };

/** The harnesses as the engine sees them, or why there are none. */
export async function harnesses(): Promise<{ harnesses: Harness[]; problem?: string }> {
  return api<{ harnesses: Harness[]; problem?: string }>('/api/assistant/harnesses');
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
    if (turn) void fetch('/api/assistant/turns/' + turn, { method: 'DELETE' }).catch(() => undefined);
  };
  const done = (async (): Promise<TurnEnd> => {
    const response = await fetch('/api/assistant/turns', {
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
      buffered += value.replaceAll('\r\n', '\n');
      let at: number;
      while ((at = buffered.indexOf('\n\n')) >= 0) {
        const { name, data } = parse(buffered.slice(0, at));
        buffered = buffered.slice(at + 2);
        const value = data ? (JSON.parse(data) as Record<string, unknown>) : {};
        if (name === 'turn' && typeof value.turn === 'string') {
          turn = value.turn;
          if (stopped) stop();
        } else if (name === 'text' && typeof value.text === 'string') events.text?.(value.text);
        else if (name === 'tool') {
          events.tool?.({
            tool: typeof value.tool === 'string' ? value.tool : '',
            summary: typeof value.summary === 'string' ? value.summary : '',
          });
        } else if (name === 'open' && typeof value.url === 'string') events.open?.(value.url);
        else if (name === 'session' && typeof value.session === 'string') events.session?.(value.session);
        else if (name === 'done') return value as TurnEnd;
      }
    }
    return stopped
      ? { ok: false, text: '', cancelled: true }
      : { ok: false, text: '', error: 'The request ended without its reply.' };
  })();
  return { done, stop };
}

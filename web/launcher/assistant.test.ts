// The sidebar's turn client, on a stand-in fetch: server-sent events that come in pieces, in order, to their end; and
// Stop, which asks the engine to cancel the turn it names.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { runTurn } from './assistant.ts';

const events = [
  'event: turn\ndata: {"turn":"0123456789abcdef"}\n\n',
  'event: session\ndata: {"session":"s-1"}\n\n',
  'event: text\ndata: {"text":"Hel"}\n\n',
  'event: tool\ndata: {"tool":"mcp__skalet__open_app","summary":"Opened Notes"}\n\n',
  'event: open\ndata: {"url":"http://127.0.0.1:4110"}\n\n',
  'event: text\ndata: {"text":"Hello."}\n\n',
  'event: done\ndata: {"ok":true,"text":"Hello."}\n\n',
];

/** The address a fetch was asked for, whichever form it came in. */
function addressOf(input: string | URL | Request): string {
  if (typeof input === 'string') return input;
  return input instanceof URL ? input.href : input.url;
}

/** A fetch whose turn answers the events cut into pieces of a few bytes, and which notes every request. */
function standIn(asked: string[]) {
  globalThis.fetch = async (input: string | URL | Request, init?: RequestInit) => {
    const url = addressOf(input);
    asked.push((init?.method ?? 'GET') + ' ' + url);
    if (init?.method === 'DELETE') return new Response(null, { status: 204 });
    const whole = new TextEncoder().encode(events.join(''));
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        for (let at = 0; at < whole.length; at += 7) controller.enqueue(whole.slice(at, at + 7));
        controller.close();
      },
    });
    return new Response(body, { status: 200, headers: { 'content-type': 'text/event-stream' } });
  };
}

test('a turn hands on its events in order, whatever pieces they come in, and ends with its reply', async () => {
  const asked: string[] = [];
  standIn(asked);
  const seen: string[] = [];
  const turn = runTurn(
    { harness: 'claude-code', prompt: 'open notes' },
    {
      session: (session) => seen.push('session ' + session),
      text: (text) => seen.push('text ' + text),
      tool: ({ summary }) => seen.push('tool ' + summary),
      open: (url) => seen.push('open ' + url),
    },
  );
  const end = await turn.done;
  assert.deepEqual(seen, ['session s-1', 'text Hel', 'tool Opened Notes', 'open http://127.0.0.1:4110', 'text Hello.']);
  assert.deepEqual(end, { ok: true, text: 'Hello.' });
  assert.deepEqual(asked, ['POST /api/assistant/turns']);
});

test('Stop asks the engine to cancel the turn it names', async () => {
  const asked: string[] = [];
  standIn(asked);
  const turn = runTurn({ harness: 'codex', prompt: 'a long story' }, {});
  turn.stop();
  await turn.done;
  assert.deepEqual(asked, ['POST /api/assistant/turns', 'DELETE /api/assistant/turns/0123456789abcdef']);
});

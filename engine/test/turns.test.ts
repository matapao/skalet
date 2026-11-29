// A turn: its events in order as they come and its stream's end; the run the core is asked for, in a fresh empty folder
// that goes after it, with Skalet's owner tools for its turn; its end by DELETE or by its client going away; and a turn
// on a runtime that isn't ready, which ends at once in its runtime's words.
import assert from 'node:assert/strict';
import { existsSync, readdirSync } from 'node:fs';
import { request as httpRequest, type IncomingMessage } from 'node:http';
import { join } from 'node:path';
import { test } from 'node:test';
import { setTimeout as sleep } from 'node:timers/promises';
import { SimulatedRuntime } from '@skalet/core/runtime';
import { SYSTEM_PROMPT } from '../src/agents.ts';
import { MAX_TURNS } from '../src/turns.ts';
import { AUTH, Events, FakeRuntime, runtime, postTurn, startEngine, TOOLS, turnBody, UUID } from './support.ts';

const SESSION = '0b7cd5e2-8c7e-4d8e-9a4b-2f1c3d4e5f60';

test('a turn streams its session, its reply so far and its tool calls, each as it comes, then done, and ends', async (t) => {
  const fake = new FakeRuntime();
  const engine = await startEngine(t, [runtime('claude-code', fake)]);
  const response = await postTurn(engine, turnBody());
  assert.equal(response.status, 200);
  assert.match(response.headers.get('content-type') ?? '', /^text\/event-stream/);
  const events = new Events(response);
  const run = await fake.nth(0);
  // Each event is read before the next is reported: none waits for another to be sent.
  run.report({ type: 'session', sessionId: SESSION });
  assert.deepEqual(await events.next(), { name: 'session', data: { session: SESSION } });
  run.report({ type: 'settings', settings: [{ id: 'model', name: 'Model', value: 'Sonnet' }] });
  run.report({ type: 'text', text: 'Let me look' });
  assert.deepEqual(await events.next(), { name: 'text', data: { text: 'Let me look' } });
  run.report({
    type: 'tool',
    tool: 'mcp__skalet__apps',
    summary: 'skalet: apps',
    call: 'call-1',
    mcp: { server: 'skalet', tool: 'apps' },
  });
  assert.deepEqual(await events.next(), {
    name: 'tool',
    data: { tool: 'mcp__skalet__apps', summary: 'skalet: apps', mcp: { server: 'skalet', tool: 'apps' } },
  });
  run.report({ type: 'helper-done', call: 'call-1', ok: true });
  run.report({ type: 'file', file: 'notes.md' });
  run.report({
    type: 'tool',
    tool: 'Read',
    summary: 'Read notes.md',
    call: 'call-2',
    parent: 'call-0',
    helper: 'Look',
  });
  assert.deepEqual(await events.next(), { name: 'tool', data: { tool: 'Read', summary: 'Read notes.md' } });
  run.report({ type: 'text', text: 'You have two apps: Notes and Hello.' });
  assert.deepEqual(await events.next(), { name: 'text', data: { text: 'You have two apps: Notes and Hello.' } });
  run.finish({ ok: true, text: 'You have two apps: Notes and Hello.' });
  assert.deepEqual(await events.next(), {
    name: 'done',
    data: { ok: true, text: 'You have two apps: Notes and Hello.' },
  });
  assert.equal(await events.next(), null);
});

test('the events as they go over the wire: an event line and one data line each, a blank line after', async (t) => {
  const fake = new FakeRuntime({}, (run) => {
    run.report({ type: 'session', sessionId: SESSION });
    run.report({ type: 'text', text: 'Line one\nLine two "quoted"' });
    run.finish({ ok: false, text: 'Line one', error: 'Your account is at its usage limit.', ended: 'usage-limit' });
  });
  const engine = await startEngine(t, [runtime('codex', fake)]);
  const response = await postTurn(engine, turnBody({ runtime: 'codex' }));
  assert.equal(
    await response.text(),
    `event: session\ndata: {"session":"${SESSION}"}\n\n` +
      'event: text\ndata: {"text":"Line one\\nLine two \\"quoted\\""}\n\n' +
      'event: done\ndata: {"ok":false,"text":"Line one","error":"Your account is at its usage limit.","ended":"usage-limit"}\n\n',
  );
});

test("a turn's run: to read, in a fresh empty folder of its own, with Skalet's owner tools for its turn, and no asks", async (t) => {
  const fake = new FakeRuntime();
  const engine = await startEngine(t, [runtime('claude-code', fake)]);
  const response = await postTurn(engine, turnBody({ turn: 'abc123xyz', model: 'strong', effort: 'high' }));
  const run = await fake.nth(0);
  const folder = join(engine.root, 'turns', 'abc123xyz');
  assert.deepEqual(run.spec, {
    cwd: folder,
    prompt: 'What apps do I have?',
    systemPrompt: SYSTEM_PROMPT,
    model: 'strong',
    effort: 'high',
    sessionId: run.spec.sessionId,
    resume: false,
    mcpServers: [
      {
        name: 'skalet',
        transport: 'http',
        url: `${TOOLS.url}?turn=abc123xyz`,
        headers: { authorization: `Bearer ${TOOLS.token}` },
      },
    ],
    purpose: 'read',
    timeoutMs: 10 * 60_000,
  });
  assert.match(run.spec.sessionId, UUID);
  assert.deepEqual(run.folder, { there: true, holds: [] });
  run.finish({ ok: true, text: 'Two.' });
  await response.text();
  await engine.turns.idle();
  assert.equal(existsSync(folder), false, "the turn's folder went after it");
  assert.deepEqual(readdirSync(join(engine.root, 'turns')), []);
});

test("a session given is resumed; no model or effort is the runtime's own default", async (t) => {
  const fake = new FakeRuntime({}, (run) => run.finish({ ok: true, text: 'Done.' }));
  const engine = await startEngine(t, [runtime('codex', fake)]);
  await (await postTurn(engine, turnBody({ runtime: 'codex', session: SESSION, model: '', effort: '' }))).text();
  const [spec] = fake.runs.map((run) => run.spec);
  assert.equal(spec?.sessionId, SESSION);
  assert.equal(spec?.resume, true);
  assert.equal(spec?.model, '');
  assert.equal(spec !== undefined && 'effort' in spec, false);
});

test("the core's SimulatedRuntime, through a whole turn: its tool call, then its placeholder reply", async (t) => {
  const engine = await startEngine(t, [runtime('codex', new SimulatedRuntime(0.01))]);
  const response = await postTurn(engine, turnBody({ runtime: 'codex', prompt: 'Start my notes app' }));
  assert.deepEqual(await new Events(response).rest(), [
    { name: 'tool', data: { tool: 'Read', summary: 'Read (simulated)' } },
    { name: 'done', data: { ok: true, text: '[Simulated: no model was called] Start my notes app' } },
  ]);
  await engine.turns.idle();
  assert.deepEqual(readdirSync(join(engine.root, 'turns')), []);
});

test('DELETE /turns/<turn> cancels a turn under way: 204, and its stream ends with done {cancelled: true}', async (t) => {
  const fake = new FakeRuntime();
  const engine = await startEngine(t, [runtime('claude-code', fake)]);
  const events = new Events(await postTurn(engine, turnBody()));
  const run = await fake.nth(0);
  run.report({ type: 'text', text: 'Starting' });
  assert.deepEqual(await events.next(), { name: 'text', data: { text: 'Starting' } });
  const cancelled = await fetch(`${engine.url}/turns/turn0001`, { method: 'DELETE', headers: AUTH });
  assert.equal(cancelled.status, 204);
  assert.equal(await cancelled.text(), '');
  assert.equal(run.cancels, 1);
  assert.deepEqual(await events.rest(), [
    { name: 'done', data: { ok: false, text: '', error: 'Cancelled', cancelled: true } },
  ]);
  // Over now, as one that never was.
  for (const turn of ['turn0001', 'turn0002']) {
    const again = await fetch(`${engine.url}/turns/${turn}`, { method: 'DELETE', headers: AUTH });
    assert.equal(again.status, 404);
  }
  await engine.turns.idle();
  assert.equal(existsSync(run.spec.cwd), false);
});

test('a turn cancelled while its runtime gets ready never runs, and ends cancelled', async (t) => {
  const fake = new FakeRuntime();
  const preparing = Promise.withResolvers<void>();
  const prepare = (signal: AbortSignal) => {
    preparing.resolve();
    return new Promise<void>((_, reject) => signal.addEventListener('abort', () => reject(new Error('Stopped.'))));
  };
  const engine = await startEngine(t, [runtime('claude-code', fake, { prepare })]);
  const events = new Events(await postTurn(engine, turnBody()));
  await preparing.promise;
  assert.equal((await fetch(`${engine.url}/turns/turn0001`, { method: 'DELETE', headers: AUTH })).status, 204);
  assert.deepEqual(await events.rest(), [
    { name: 'done', data: { ok: false, text: '', error: 'Cancelled', cancelled: true } },
  ]);
  assert.equal(fake.runs.length, 0);
});

test("a client that goes away cancels its turn, and the turn's folder goes", async (t) => {
  const fake = new FakeRuntime();
  const engine = await startEngine(t, [runtime('claude-code', fake)]);
  const request = httpRequest(`${engine.url}/turns`, {
    method: 'POST',
    headers: { ...AUTH, 'content-type': 'application/json' },
  });
  const answered = new Promise<IncomingMessage>((resolve) => request.on('response', resolve));
  request.on('error', () => undefined);
  request.end(JSON.stringify(turnBody()));
  assert.equal((await answered).statusCode, 200);
  const run = await fake.nth(0);
  request.destroy();
  while (run.cancels === 0) await sleep(5);
  await engine.turns.idle();
  assert.equal(existsSync(run.spec.cwd), false);
  assert.equal((await fetch(`${engine.url}/turns/turn0001`, { method: 'DELETE', headers: AUTH })).status, 404);
});

test("a turn on a runtime that isn't ready ends at once with done {ok: false} in its runtime's words", async (t) => {
  const signedOut = new FakeRuntime({
    ok: false,
    fix: 'login',
    program: '/bin/claude',
    detail: 'Claude Code · not logged in',
  });
  const missing = "Codex wasn't found on this computer. Install it, or show Skalet where it is.";
  const notFound = new FakeRuntime({ ok: false, fix: 'find', detail: missing });
  const engine = await startEngine(t, [runtime('claude-code', signedOut), runtime('codex', notFound)]);
  const cases: [string, string][] = [
    ['claude-code', "Sign in to Claude Code in Skalet's settings."],
    ['codex', missing],
  ];
  for (const [id, words] of cases) {
    const response = await postTurn(engine, turnBody({ runtime: id }));
    assert.equal(response.status, 200);
    assert.deepEqual(await new Events(response).rest(), [
      { name: 'done', data: { ok: false, text: '', error: words } },
    ]);
  }
  assert.equal(signedOut.runs.length + notFound.runs.length, 0);
  await engine.turns.idle();
  assert.deepEqual(readdirSync(join(engine.root, 'turns')), []);
});

test('a runtime that fails to get ready ends its turn with why, and runs nothing', async (t) => {
  const fake = new FakeRuntime();
  const prepare = () => Promise.reject(new Error("Claude Code's SDK could not be fetched from the npm registry."));
  const engine = await startEngine(t, [runtime('claude-code', fake, { prepare })]);
  assert.deepEqual(await new Events(await postTurn(engine, turnBody())).rest(), [
    {
      name: 'done',
      data: { ok: false, text: '', error: "Claude Code's SDK could not be fetched from the npm registry." },
    },
  ]);
  assert.equal(fake.runs.length, 0);
});

test('a run that fails says why, or that it could not complete; one that throws ends its turn too', async (t) => {
  const failing = new FakeRuntime({}, (run) => run.finish({ ok: false, text: '' }));
  const throwing = new FakeRuntime();
  throwing.run = () => {
    throw new Error('The runtime broke.');
  };
  const engine = await startEngine(t, [runtime('claude-code', failing), runtime('codex', throwing)]);
  assert.deepEqual(await new Events(await postTurn(engine, turnBody())).rest(), [
    { name: 'done', data: { ok: false, text: '', error: 'Claude Code could not complete the turn.' } },
  ]);
  assert.deepEqual(await new Events(await postTurn(engine, turnBody({ turn: 'turn0002', runtime: 'codex' }))).rest(), [
    { name: 'done', data: { ok: false, text: '', error: 'The runtime broke.' } },
  ]);
  await engine.turns.idle();
  assert.deepEqual(readdirSync(join(engine.root, 'turns')), []);
});

test(`a turn's id is used once at a time (409), and at most ${MAX_TURNS} turns run at once (429)`, async (t) => {
  const fake = new FakeRuntime();
  const engine = await startEngine(t, [runtime('claude-code', fake)]);
  const streams = [];
  for (let n = 1; n <= MAX_TURNS; n++)
    streams.push(new Events(await postTurn(engine, turnBody({ turn: `turn000${n}` }))));
  await fake.nth(MAX_TURNS - 1);
  const again = await postTurn(engine, turnBody({ turn: 'turn0001' }));
  assert.equal(again.status, 409);
  const more = await postTurn(engine, turnBody({ turn: 'turn0009' }));
  assert.equal(more.status, 429);
  assert.equal(typeof ((await more.json()) as { error?: unknown }).error, 'string');
  for (const run of fake.runs) run.finish({ ok: true, text: 'Done.' });
  for (const stream of streams) assert.equal((await stream.rest()).at(-1)?.name, 'done');
  assert.equal(fake.runs.length, MAX_TURNS);
});

test('closing the engine cancels its turns and waits for their folders to go', async (t) => {
  const fake = new FakeRuntime();
  const engine = await startEngine(t, [runtime('claude-code', fake)]);
  const events = new Events(await postTurn(engine, turnBody()));
  const run = await fake.nth(0);
  await engine.turns.close();
  assert.equal(run.cancels, 1);
  assert.equal(existsSync(run.spec.cwd), false);
  assert.equal((await events.rest()).at(-1)?.name, 'done');
});

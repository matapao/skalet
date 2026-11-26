// The engine's API at its door: the health check open to Skalet's own, every other request only through Skalet, each
// path and method answered or refused, and a turn's body checked strictly before anything runs.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { PROMPT_CHARS, parseTurn } from '../src/request.ts';
import { AUTH, FakeRuntime, harness, postTurn, startEngine, TOKEN, turnBody } from './support.ts';

test('GET /health answers without the proxy token, as Skalet asks it, with it or with another', async (t) => {
  const engine = await startEngine(t, [harness('claude-code', new FakeRuntime())]);
  for (const headers of [{}, { 'x-skalet-proxy': 'not the token' }, AUTH]) {
    const response = await fetch(`${engine.url}/health`, { headers });
    assert.equal(response.status, 200);
    assert.deepEqual(await response.json(), { ok: true });
  }
});

test('every other request without the proxy token, or with another, is refused with 403, and nothing runs', async (t) => {
  const fake = new FakeRuntime();
  const engine = await startEngine(t, [harness('claude-code', fake)]);
  const requests: [string, string][] = [
    ['GET', '/harnesses'],
    ['POST', '/turns'],
    ['DELETE', '/turns/turn0001'],
    ['POST', '/health'],
    ['GET', '/nowhere'],
    ['GET', '/health/'],
  ];
  const wrong = [{}, { 'x-skalet-proxy': '' }, { 'x-skalet-proxy': TOKEN.slice(1) }, { 'x-skalet-proxy': `${TOKEN}x` }];
  for (const headers of wrong) {
    for (const [method, path] of requests) {
      const response = await fetch(engine.url + path, {
        method,
        headers: { ...headers, 'content-type': 'application/json' },
        ...(method === 'POST' ? { body: JSON.stringify(turnBody()) } : {}),
      });
      assert.equal(response.status, 403, `${method} ${path} with ${JSON.stringify(headers)}`);
      assert.deepEqual(await response.json(), { error: 'Through Skalet only.' });
    }
  }
  assert.equal(fake.runs.length, 0);
  assert.equal(fake.checks, 0);
});

test('a path that is not there is 404, and a method a path does not take is 405 with what it takes', async (t) => {
  const engine = await startEngine(t, [harness('claude-code', new FakeRuntime())]);
  const cases: [string, string, number, string?][] = [
    ['GET', '/nowhere', 404],
    ['GET', '/turns/turn0001/more', 405, 'DELETE'],
    ['DELETE', '/turns/turn0001/more', 404],
    ['DELETE', '/turns/NOT-A-TURN', 404],
    ['DELETE', '/turns/', 404],
    ['DELETE', '/turns/turn0001', 404],
    ['PUT', '/harnesses', 405, 'GET'],
    ['GET', '/turns', 405, 'POST'],
    ['POST', '/health', 405, 'GET'],
  ];
  for (const [method, path, status, allow] of cases) {
    const response = await fetch(engine.url + path, { method, headers: AUTH });
    assert.equal(response.status, status, `${method} ${path}`);
    assert.equal(response.headers.get('allow'), allow ?? null, `${method} ${path}`);
    assert.equal(typeof ((await response.json()) as { error?: unknown }).error, 'string');
  }
});

test('a turn whose body is not as it must be is refused with 400 and its reason, before anything runs', async (t) => {
  const fake = new FakeRuntime();
  const engine = await startEngine(t, [harness('claude-code', fake), harness('codex', new FakeRuntime())]);
  const bodies: [string, unknown, Record<string, string>?][] = [
    ['not JSON', '{"turn": '],
    ['not UTF-8', new Uint8Array([0x7b, 0xff, 0x7d])],
    ['JSON sent as text', JSON.stringify(turnBody()), { 'content-type': 'text/plain' }],
    ['no content type', JSON.stringify(turnBody()), { 'content-type': '' }],
    ['an array', [turnBody()]],
    ['null', null],
    ['a string', '"turn0001"'],
    ['another field', turnBody({ cwd: '/' })],
    ['__proto__', `{"__proto__": {}, ${JSON.stringify(turnBody()).slice(1)}`],
    ['no turn', turnBody({ turn: undefined })],
    ['a turn in capitals', turnBody({ turn: 'TURN0001' })],
    ['a turn too short', turnBody({ turn: 'turn001' })],
    ['a turn too long', turnBody({ turn: 'a'.repeat(33) })],
    ['a turn as a path', turnBody({ turn: '../turn01' })],
    ['a turn as a number', turnBody({ turn: 12345678 })],
    ['no harness', turnBody({ harness: undefined })],
    ['another harness', turnBody({ harness: 'gemini' })],
    ['no prompt', turnBody({ prompt: undefined })],
    ['an empty prompt', turnBody({ prompt: '' })],
    ['a prompt too long', turnBody({ prompt: 'x'.repeat(PROMPT_CHARS + 1) })],
    ['a prompt as a list', turnBody({ prompt: ['Hi'] })],
    ['a model by its name', turnBody({ model: 'opus' })],
    ['a model as null', turnBody({ model: null })],
    ['an effort Claude Code has not', turnBody({ effort: 'minimal' })],
    ['an effort as a number', turnBody({ effort: 3 })],
    ['a session as an option', turnBody({ session: '--help' })],
    ['a session with a space', turnBody({ session: 'a b' })],
    ['a session too long', turnBody({ session: 'a'.repeat(129) })],
    ['a body too large', turnBody({ prompt: 'x'.repeat(70 * 1024) })],
  ];
  for (const [what, body, headers] of bodies) {
    const response = await postTurn(engine, body, headers);
    assert.equal(response.status, 400, what);
    const { error } = (await response.json()) as { error?: unknown };
    assert.equal(typeof error, 'string', what);
  }
  assert.equal(fake.runs.length, 0);
});

test("a turn's fields: its prompt counted in characters, not UTF-16 units, and each optional one empty or as it must be", () => {
  const emoji = '\u{1F600}';
  const accepted = [
    turnBody({ prompt: emoji.repeat(PROMPT_CHARS) }),
    turnBody({ prompt: 'x'.repeat(PROMPT_CHARS) }),
    turnBody({ model: '', effort: '', session: '' }),
    turnBody({ model: 'fast', effort: 'max', session: '0b7cd5e2-8c7e-4d8e-9a4b-2f1c3d4e5f60' }),
    turnBody({ harness: 'codex', model: 'strong', effort: 'minimal', session: 'thread_0199.a:b-c' }),
    turnBody({ turn: 'a'.repeat(32) }),
  ];
  for (const body of accepted) assert.equal(parseTurn(body).ok, true, JSON.stringify(body).slice(0, 80));
  const refused = parseTurn(turnBody({ prompt: emoji.repeat(PROMPT_CHARS + 1) }));
  assert.deepEqual(refused, {
    ok: false,
    error: `prompt holds 1 to ${PROMPT_CHARS} characters, not ${PROMPT_CHARS + 1}.`,
  });
  assert.deepEqual(parseTurn(turnBody({ model: 'balanced', effort: 'high', session: 'abc' })), {
    ok: true,
    request: {
      turn: 'turn0001',
      harness: 'claude-code',
      prompt: 'What apps do I have?',
      model: 'balanced',
      effort: 'high',
      session: 'abc',
    },
  });
});

// Actions Skalet refuses, and what a page may not send at all: an observer's act, a value over shared-state-v1's
// bounds, a space without rules, a stale seq; and act, send and the binary lane refusing non-JSON, bad destinations
// and channels, and messages over the space's limits, before anything leaves the page.
import assert from '../testing/assert.ts';
import { test, type TestContext } from '../testing/runner.ts';
import { spaces, type JoinOptions, type Rejection } from './index.ts';
import { SpacesServer, type OpenRequest } from './testing/server.ts';
import { record, until } from './testing/util.ts';

function setup(t: TestContext, open: OpenRequest = {}) {
  const server = new SpacesServer({ tickMs: 10 });
  t.after(() => server.stop());
  const opened = server.open(open);
  const join = async (options: JoinOptions = {}) => {
    const space = await spaces.join({ link: opened.link, WebSocket: server.WebSocket, ...options });
    t.after(() => space.leave());
    return space;
  };
  return { server, opened, join };
}

test('an observer’s act is forbidden, a value over the bounds invalid, and each rejection brings its action back', async (t) => {
  const { join } = setup(t, { rules: 'shared-state-v1' });
  const a = await join({ name: 'A' });
  const o = await join({ name: 'O', role: 'observer' });
  const rejected: Rejection[] = [];
  a.on('rejected', (r) => rejected.push(r));
  o.on('rejected', (r) => rejected.push(r));
  o.act({ watch: true });
  a.act({ text: 'x'.repeat(5000) });
  await until(() => rejected.length === 2, 1000, 'two rejections');
  assert.deepEqual(rejected, [
    { seq: 1, code: 'forbidden', message: "An observer doesn't act.", action: { watch: true } },
    { seq: 1, code: 'invalid-action', message: 'Send a compact JSON state.', action: { text: 'x'.repeat(5000) } },
  ]);
  // The rejected act is settled: the next one is seq 2, and the state acks it.
  const states = record(a, ['state']);
  a.act({ ok: 1 });
  await until(() => JSON.stringify(states.at(-1)?.[1] ?? null).includes('"ok"'), 1000, 'a state');
  assert.deepEqual(states.at(-1)?.[2], { tick: 1, ack: 2 });
  assert.deepEqual(o.state, { [a.member.id]: { ok: 1 } });
});

test('a space without rules has nowhere to send an act: it is forbidden', async (t) => {
  const { join } = setup(t);
  const a = await join();
  const rejected: Rejection[] = [];
  a.on('rejected', (r) => rejected.push(r));
  a.act('anything');
  await until(() => rejected.length === 1, 1000, 'the rejection');
  assert.deepEqual(rejected, [
    { seq: 1, code: 'forbidden', message: 'This space has no rules to act on.', action: 'anything' },
  ]);
});

test('Skalet rejects an act at or below the member’s ack as stale', async (t) => {
  const { server, opened } = setup(t, { rules: 'shared-state-v1' });
  // nosemgrep: javascript.lang.security.detect-insecure-websocket.detect-insecure-websocket -- a test, against a stand-in server
  const ws = new server.WebSocket('ws://app.test/.skalet/spaces', ['skalet.spaces.v1.json']);
  const got: Record<string, unknown>[] = [];
  ws.onmessage = (event) => got.push(JSON.parse(event.data as string) as Record<string, unknown>);
  await new Promise((done) => (ws.onopen = done));
  const say = (m: unknown) => ws.send(JSON.stringify(m));
  say({
    jsonrpc: '2.0',
    id: 1,
    method: 'space.hello',
    params: {
      protocol: 1,
      space: opened.space,
      credential: { invite: opened.invite, name: 'Raw', role: 'participant' },
      features: [],
    },
  });
  say({ jsonrpc: '2.0', method: 'space.act', params: { seq: 5, action: 1 } });
  say({ jsonrpc: '2.0', method: 'space.act', params: { seq: 5, action: 2 } });
  say({ jsonrpc: '2.0', method: 'space.act', params: { seq: 3, action: 3 } });
  await until(() => got.filter((m) => m.method === 'space.rejected').length === 2, 1000, 'the stale ones');
  const rejected = got.filter((m) => m.method === 'space.rejected').map((m) => m.params);
  assert.deepEqual(rejected, [
    { seq: 5, code: 'stale-action', message: 'This action was already received.' },
    { seq: 3, code: 'stale-action', message: 'This action was already received.' },
  ]);
  // Without leader.v1 or time.v1 asked for, the result has only the features that are always on, and no leader.
  const result = got.find((m) => m.id === 1)?.result as Record<string, unknown>;
  assert.deepEqual([result.features, 'leader' in result], [['members.v1', 'state.v1'], false]);
  ws.close(1000);
});

test('act, send and the binary lane refuse what they can’t send, before anything leaves the page', async (t) => {
  const { server, join } = setup(t, { binary: true, limits: { jsonBytes: 200, binaryBytes: 64 } });
  const space = await join({ binary: true });
  const binary = space.binary;
  assert.ok(binary);
  assert.equal(space.limits.jsonBytes, 200);
  const sent = () => [...server.sockets].reduce((n, s) => n + s.sent.length, 0);
  const before = sent();
  assert.throws(() => space.act(undefined), TypeError);
  assert.throws(() => space.act(() => 1), TypeError);
  assert.throws(() => space.act({ n: 1n }), TypeError);
  assert.throws(() => space.send('everyone' as 'all', 1, 'x'), RangeError);
  assert.throws(() => space.send(254, 1, 'x'), RangeError);
  assert.throws(() => space.send('all', 256, 'x'), RangeError);
  assert.throws(() => space.send('all', 1.5, 'x'), RangeError);
  assert.throws(() => space.act('x'.repeat(200)), /over the space limit of 200/);
  assert.throws(() => space.send('all', 1, 'x'.repeat(200)), /over the space limit of 200/);
  assert.throws(() => binary.send('all', 16, new Uint8Array(65)), /65 bytes is over the space limit of 64/);
  assert.throws(() => binary.send('nobody' as 'all', 16, new Uint8Array(1)), RangeError);
  assert.throws(() => binary.stream('all', -1, new Uint8Array(1)), RangeError);
  assert.throws(() => binary.send('all', 1, 'text' as unknown as Uint8Array), TypeError);
  await until(() => true);
  assert.equal(sent(), before, 'nothing was sent');
  binary.send('all', 16, new Uint8Array(64));
  space.send('all', 1, 'x'.repeat(100));
});

// A network space across lost links: reconnecting with the resume token, the status events, what waited while the link
// was down, a reload resuming from session storage, a refused resume, the close codes that end a space, and giving up
// after the eighth attempt.
import assert from '../testing/assert.ts';
import { test, type TestContext } from '../testing/runner.ts';
import { setEnvironment } from './env.ts';
import { spaces, type Closed, type JoinOptions, type Space } from './index.ts';
import { SpacesServer, type OpenRequest } from './testing/server.ts';
import { memoryStorage, newest, record, texts, until, wait } from './testing/util.ts';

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

const closedWith = (space: Space): Promise<Closed> => new Promise((done) => space.on('closed', done));

test('a lost link reconnects with the resume token to the same member; the others see it away and back', async (t) => {
  const { server, join } = setup(t);
  const a = await join({ name: 'A' });
  const b = await join({ name: 'B' });
  await until(() => a.members.length === 2, 1000, 'A seeing B');
  const socket = newest(server.sockets);
  const statuses = record(b, ['status']);
  const presence: unknown[] = [];
  a.on('members', (members) => presence.push(members.map((m) => [m.n, m.connected, m.away])));
  const began = performance.now();
  socket.kill();
  await until(() => statuses.length === 2, 3000, 'reconnecting, then connected');
  assert.ok(performance.now() - began >= 440, 'the first attempt waits 450 ms');
  assert.deepEqual(statuses, [
    ['status', 'reconnecting'],
    ['status', 'connected'],
  ]);
  const again = newest(server.sockets);
  assert.notEqual(again, socket);
  const hello = texts(again.sent)[0]?.params as { credential: unknown };
  const result = texts(socket.received)[0]?.result as { resume: string };
  assert.deepEqual(hello.credential, { resume: result.resume });
  assert.deepEqual([b.member.n, b.status], [2, 'connected']);
  await until(() => presence.length === 2, 1000, 'away and back');
  assert.deepEqual(presence, [
    [
      [1, true, false],
      [2, false, true],
    ],
    [
      [1, true, false],
      [2, true, false],
    ],
  ]);
});

test('what was sent while the link was down goes once it is back, in order; acts Skalet had are not sent again', async (t) => {
  const { server, join } = setup(t, { rules: 'shared-state-v1' });
  const a = await join({ name: 'A' });
  const b = await join({ name: 'B' });
  const heard: unknown[] = [];
  a.on('message', (from, channel, data) => heard.push([from, channel, data]));
  b.act({ v: 1 });
  newest(server.sockets).kill(); // the act went before the link dropped
  await until(() => b.status === 'reconnecting', 1000, 'the drop');
  b.act({ v: 2 });
  b.send('all', 7, 'while away');
  b.act({ v: 3 });
  await until(() => b.status === 'connected', 3000, 'the link back');
  await until(() => JSON.stringify(a.state).includes('"v":3'), 2000, 'the last act in the state');
  assert.deepEqual(heard, [[2, 7, 'while away']]);
  const acts = [...server.sockets].flatMap((s) => texts(s.sent)).filter((m) => m.method === 'space.act');
  assert.deepEqual(
    acts.map((m) => (m.params as { seq: number }).seq),
    [2, 3],
    'the new socket sends 2 and 3 only',
  );
  const order = texts(newest(server.sockets).sent).map((m) => m.method);
  assert.deepEqual(order, ['space.hello', 'space.act', 'space.send', 'space.act']);
});

test('a reload resumes from session storage; the member’s old connection is closed as replaced', async (t) => {
  const storage = memoryStorage();
  t.after(setEnvironment({ storage: () => storage }));
  const { server, opened, join } = setup(t);
  const first = await join({ name: 'Kari' });
  const token = storage.items.get('skalet.space.' + opened.space);
  assert.ok(token);
  const ended = closedWith(first);
  const reloaded = await join({ name: 'ignored' });
  assert.deepEqual(texts(newest(server.sockets).sent)[0]?.params, {
    protocol: 1,
    space: opened.space,
    credential: { resume: token },
    features: ['members.v1', 'state.v1', 'leader.v1', 'time.v1', 'handover.v1', 'proof.v1'],
    client: { name: 'skalet-spaces', version: '0.1.0' },
  });
  assert.deepEqual([reloaded.member.n, reloaded.member.name], [1, 'Kari']);
  assert.deepEqual(await ended, { reason: 'replaced', message: 'This member connected again elsewhere.', code: 4001 });
  assert.equal(first.status, 'disconnected');
  await reloaded.leave();
  assert.equal(storage.items.has('skalet.space.' + opened.space), false, 'leaving forgets the token');
});

test('a resume Skalet refuses falls back on the link’s invite; a member gone for good comes back as expired', async (t) => {
  const storage = memoryStorage();
  t.after(setEnvironment({ storage: () => storage }));
  const { server, opened, join } = setup(t, { graceMs: 100 });
  storage.setItem('skalet.space.' + opened.space, 'stale-token');
  const space = await join({ name: 'Ola' });
  const hellos = [...server.sockets].map((s) => texts(s.sent)[0]?.params as { credential: unknown });
  assert.deepEqual(
    hellos.map((h) => h.credential),
    [{ invite: opened.invite, name: 'Ola', role: 'participant' }],
  );
  assert.equal(space.member.name, 'Ola');
  assert.notEqual(storage.getItem('skalet.space.' + opened.space), 'stale-token');

  // Away past its grace, the member is gone: its resume comes back expired, and the space ends.
  const ended = closedWith(space);
  newest(server.sockets).kill();
  const closed = await ended;
  assert.deepEqual([closed.reason, closed.code], ['credential-expired', 0]);
  assert.equal(storage.items.has('skalet.space.' + opened.space), false);
});

test('the close codes that end a space: 4002 with the space’s reason, 4003, and 1000', async (t) => {
  const { server, opened, join } = setup(t);
  const a = await join({ name: 'A' });
  const b = await join({ name: 'B' });
  const c = await join({ name: 'C' });
  const endA = closedWith(a),
    endB = closedWith(b),
    endC = closedWith(c);
  server.expire(opened.space, 1);
  assert.deepEqual(await endA, {
    reason: 'credential-expired',
    message: 'This member’s credential expired.',
    code: 4003,
  });
  [...server.conns].find((conn) => conn.member?.n === 2)?.close(1000, 'done');
  assert.deepEqual(await endB, { reason: 'left', message: 'done', code: 1000 });
  server.close(opened.space, 'app-updated', 'The app updated.');
  assert.deepEqual(await endC, { reason: 'app-updated', message: 'The app updated.', code: 4002 });
  await wait(600); // no attempt to come back
  assert.equal(server.sockets.size, 0);
  assert.deepEqual([a.status, b.status, c.status], ['disconnected', 'disconnected', 'disconnected']);
});

test('the page coming back online tries again at once', async (t) => {
  let wake = (): void => {};
  t.after(setEnvironment({ wake: (fn) => ((wake = fn), () => {}) }));
  const { server, join } = setup(t);
  const space = await join();
  newest(server.sockets).kill();
  await until(() => space.status === 'reconnecting', 1000, 'the drop');
  const began = performance.now();
  wake();
  await until(() => space.status === 'connected', 1000, 'the link back');
  assert.ok(performance.now() - began < 300, 'well before the 450 ms attempt');
});

const scheduleTask = globalThis.setTimeout.bind(globalThis);
test('after eight failed attempts, 450 ms × the attempt apart, the space ends as lost', async (t) => {
  const { server, join } = setup(t);
  const space = await join();
  const seen = record(space, ['status', 'closed']);
  t.mock.timers.enable({ apis: ['setTimeout'] });
  server.refusing = true;
  newest(server.sockets).kill();
  const settle = () => new Promise((done) => scheduleTask(done, 0));
  await settle();
  assert.deepEqual(seen, [['status', 'reconnecting']]);
  const before = server.attempts;
  for (let attempt = 1; attempt <= 8; attempt++) {
    t.mock.timers.tick(450 * attempt - 1);
    await settle();
    assert.equal(server.attempts - before, attempt - 1, 'attempt ' + attempt + ' not yet');
    t.mock.timers.tick(1);
    await settle();
    assert.equal(server.attempts - before, attempt, 'attempt ' + attempt);
  }
  assert.deepEqual(seen.slice(1), [
    ['status', 'disconnected'],
    ['closed', { reason: 'lost', message: 'Spaces: Skalet could not be reached again.', code: 1006 }],
  ]);
});

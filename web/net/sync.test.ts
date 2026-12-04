// sync() in its snapshot and predict modes, end to end through the Spaces client and the test server: alone, carrying
// on alone, the leader's state on every member, what changed sent entity by entity, a late joiner, a new leader, away
// and back, prediction, and an observer that watches.
import assert from '../testing/assert.ts';
import { test, type TestContext } from '../testing/runner.ts';
import { setEnvironment } from '../spaces/env.ts';
import { spaces, type WebSocketLike } from '../spaces/index.ts';
import { asFrame, asParent, windows } from '../spaces/testing/windows.ts';
import { connect, LEADER, sync, type ModeName, type Reader, type Session, type SyncOptions } from './index.ts';
import { dots, memorySpace, positions, until, wait } from './testing/fixture.ts';

function start(t: TestContext, hooks: Parameters<typeof sync>[0], options: SyncOptions) {
  const session = sync(hooks, options);
  t.after(() => session.stop());
  return session;
}

function space(t: TestContext, capacity = 8) {
  const s = memorySpace(capacity);
  t.after(() => s.stop());
  return s;
}

test('sync() without a space carries on alone at once and steps the app itself', async (t) => {
  const g = dots();
  const s = start(t, g.hooks, {});
  assert.equal(await s.ready, false);
  assert.deepEqual([s.id, s.isLeader(), s.net, s.mode, g.me, g.simulating], [1, true, null, 'snapshot', 1, true]);
  g.local = { dx: 30, dy: 0 };
  await until(() => g.world.get(1)!.x > 1, 2000, 'the app stepping alone');
  assert.throws(() => s.act('x'), /act\(\) is for the actions and events modes/);
  assert.throws(
    () => sync(g.hooks, { mode: 'turbo' as ModeName }),
    /modes are snapshot, predict, actions, events, lockstep/,
  );
  // A link without a space in it is no space either.
  const alone = start(t, dots().hooks, { join: { link: 'http://app.test/#level=2' } });
  assert.equal(await alone.ready, false);
});

test('sync() carries on alone when refused, when no space comes in time, and when the space closes', async (t) => {
  const room = space(t);
  const g = dots();
  const offline: unknown[] = [];
  const wrong = 'http://app.test/#skalet.space=' + room.opened.space + '&skalet.invite=wrong';
  const refused = start(t, g.hooks, { join: room.options({ link: wrong }) });
  refused.on('offline', (reason, message) => offline.push([reason, message]));
  assert.equal(await refused.ready, false);
  assert.deepEqual(offline, [['expired', 'This link is invalid or has expired.']]);
  assert.deepEqual([refused.net, refused.isLeader(), g.simulating], [null, true, true]);

  // A Skalet that never answers: sync() gives up at its timeout.
  class Silent implements WebSocketLike {
    binaryType = '';
    readyState = 0;
    bufferedAmount = 0;
    protocol = '';
    onopen = null;
    onmessage = null;
    onclose = null;
    onerror = null;
    send() {}
    close() {}
  }
  const h = dots(),
    began = performance.now();
  const silent = start(t, h.hooks, { join: room.options({ WebSocket: Silent }), timeout: 150 });
  assert.equal(await silent.ready, false);
  assert.ok(performance.now() - began >= 140);
  assert.equal(h.simulating, true);

  const a = dots(),
    b = dots();
  const A = start(t, a.hooks, { join: room.options() });
  assert.equal(await A.ready, true);
  const B = start(t, b.hooks, { join: room.options() });
  assert.equal(await B.ready, true);
  await until(() => b.world.has(1) && b.world.has(2), 2000, 'the follower drawing both members');
  assert.equal(b.simulating, false);
  const ended: unknown[] = [];
  B.on('offline', (reason) => ended.push(reason));
  room.close();
  await until(() => ended.length === 1, 2000, 'the space closing');
  // B carries on alone from the last state it had: its own member, nobody else's, and it runs the app now.
  assert.deepEqual(
    [ended[0], B.net, B.isLeader(), b.simulating, [...b.world.keys()]],
    ['closed', null, true, true, [2]],
  );
});

test('snapshot: the leader runs the app, every member draws its state, and a late joiner gets all of it', async (t) => {
  const room = space(t);
  const a = dots(),
    b = dots(),
    c = dots();
  const A = start(t, a.hooks, { join: room.options(), rate: 40 });
  const online: unknown[] = [];
  A.on('online', (id, leaderId) => online.push([id, leaderId]));
  assert.equal(await A.ready, true);
  assert.deepEqual([A.id, A.isLeader(), online], [1, true, [[1, 1]]]);
  const B = start(t, b.hooks, { join: room.options(), rate: 40 });
  assert.equal(await B.ready, true);
  assert.deepEqual([B.id, B.isLeader(), b.me, b.simulating], [2, false, 2, false]);

  a.local = { dx: 40, dy: 0 };
  b.local = { dx: 0, dy: 40 };
  // B's input steers its member on the leader; the leader's state comes back to B.
  await until(() => (a.world.get(2)?.y ?? 0) > 2 && (b.world.get(1)?.x ?? 0) > 2, 3000, 'inputs and state going round');
  assert.equal(b.calls.step, undefined, 'a follower never steps the app');
  a.local = b.local = null;
  await wait(150);
  assert.deepEqual(positions(b.world), positions(a.world));

  // A newcomer gets the whole state, and joins it.
  const C = start(t, c.hooks, { join: room.options(), rate: 40 });
  assert.equal(await C.ready, true);
  await until(() => c.world.size === 3, 2000, 'the newcomer drawing every member');
  assert.deepEqual(positions(c.world), positions(a.world));
  assert.deepEqual(
    [...a.world.keys()].sort((x, y) => x - y),
    [1, 2, 3],
  );

  // Leaving takes the member out everywhere.
  C.leave();
  await until(() => !a.world.has(3) && !b.world.has(3), 2000, 'the member leaving');
  assert.equal(C.net, null);
});

/** A raw connection in the space, reading the leader's STATE messages as they are on the wire. */
function wireFollower(room: ReturnType<typeof memorySpace>) {
  const net = connect(room.options());
  const states: { full: boolean; seq: number; base: number; keys: string[]; gone: string[] }[] = [];
  let acking = true;
  net.on('message', (_from, channel, r: Reader) => {
    if (channel !== 0) return;
    const flags = r.u8(),
      seq = r.u16(),
      base = flags & 1 ? r.u16() : -1;
    r.f64();
    if (flags & 2) r.u16();
    const keys: string[] = [],
      gone: string[] = [];
    for (let n = r.varint(); n > 0; n--) {
      keys.push(r.str());
      r.bytes();
    }
    for (let n = r.varint(); n > 0; n--) gone.push(r.str());
    states.push({ full: !(flags & 1), seq, base, keys: keys.sort(), gone });
    // INPUT: ack the newest state, no input.
    if (acking) net.stream(LEADER, 1, net.begin().u8(1).u16(seq).u16(0).u8(0));
  });
  return { net, states, stopAcking: () => (acking = false) };
}

test('snapshot: each member gets what changed since the state it confirmed, entity by entity, and everything now and then', async (t) => {
  const room = space(t);
  const a = dots({ stepping: false });
  a.extra = { rock1: { x: 1 }, rock2: { x: 2 } };
  start(t, a.hooks, { join: room.options(), rate: 50, full: 600 });
  await wait(20);
  const f = wireFollower(room);
  t.after(() => f.net.close());
  await until(() => f.states.length >= 3, 2000, 'states');
  // The first state is everything; after it is confirmed, nothing changed, so nothing is sent.
  assert.deepEqual(f.states[0], {
    full: true,
    seq: f.states[0]!.seq,
    base: -1,
    keys: ['p1', 'p2', 'rock1', 'rock2'],
    gone: [],
  });
  const quiet = f.states.slice(1).filter((s) => !s.full);
  assert.ok(
    quiet.length >= 1 && quiet.every((s) => s.keys.length === 0 && s.gone.length === 0),
    JSON.stringify(f.states),
  );

  // One entity changes, one goes: only those.
  const seen = f.states.length;
  a.world.get(1)!.x = 5;
  delete a.extra.rock2;
  await until(() => f.states.slice(seen).some((s) => s.keys.length > 0), 2000, 'the change');
  const change = f.states.slice(seen).find((s) => s.keys.length > 0)!;
  assert.deepEqual([change.full, change.keys, change.gone], [false, ['p1'], ['rock2']]);

  // Without confirmations, each state carries everything since the last confirmed one.
  f.stopAcking();
  await wait(60);
  const unconfirmed = f.states.length;
  a.world.get(2)!.x = 7;
  await until(() => f.states.length > unconfirmed + 3, 2000, 'more states');
  const later = f.states.slice(unconfirmed + 1).filter((s) => !s.full);
  assert.ok(later.length > 0 && later.every((s) => s.keys.includes('p2')), JSON.stringify(later));

  // The safety net: a full state every 600 ms even while every state is confirmed.
  await until(() => f.states.filter((s) => s.full).length >= 2, 2000, 'a second full state');
  assert.deepEqual(f.states.filter((s) => s.full).at(-1)!.keys, ['p1', 'p2', 'rock1']);
});

test('snapshot: interest gives each member only the entities it should see', async (t) => {
  const room = space(t);
  const a = dots(),
    b = dots(),
    c = dots();
  a.extra = { secret: { x: 1, y: 1, hp: 1 } };
  a.hooks.interest = (member: number, key: string) => key !== 'secret' || member === 3;
  const keys: Record<number, Set<string>> = { 2: new Set(), 3: new Set() };
  for (const [member, g] of [
    [2, b],
    [3, c],
  ] as const) {
    const restore = g.hooks.restore!.bind(g.hooks);
    g.hooks.restore = (state: unknown) => {
      for (const k of Object.keys(state as object)) keys[member]!.add(k);
      restore(state);
    };
  }
  start(t, a.hooks, { join: room.options() });
  await wait(20);
  start(t, b.hooks, { join: room.options() });
  await wait(20);
  start(t, c.hooks, { join: room.options() });
  await until(() => keys[3]!.has('secret') && keys[2]!.has('p3'), 2000, 'states for both');
  assert.equal(keys[2]!.has('secret'), false);
});

test('snapshot: when the leader leaves, the next member carries on from its last state and the others follow it', async (t) => {
  const room = space(t);
  const a = dots(),
    b = dots(),
    c = dots();
  const A = sync(a.hooks, { join: room.options(), rate: 40 });
  await A.ready;
  const B = start(t, b.hooks, { join: room.options(), rate: 40 });
  await B.ready;
  const C = start(t, c.hooks, { join: room.options(), rate: 40 });
  await C.ready;
  b.local = { dx: 50, dy: 0 };
  await until(() => (c.world.get(2)?.x ?? 0) > 2, 3000, 'B moving under the first leader');
  const leading: boolean[] = [];
  B.on('leader', (yes) => leading.push(yes));
  A.stop();
  await until(() => B.isLeader(), 2000, 'B taking over');
  assert.deepEqual([leading, b.simulating, c.simulating], [[true], true, false]);
  // B runs the app now, from where it was, and C draws B's state; A is gone from both.
  const from = b.world.get(2)!.x;
  assert.ok(from > 2);
  await until(() => (c.world.get(2)?.x ?? 0) > from + 2, 3000, 'C following the new leader');
  assert.equal(b.world.has(1) || c.world.has(1), false);
  assert.ok((b.calls.step ?? 0) > 0);
});

test('snapshot: a dropped link comes back as the same member, and the others hear it was away', async (t) => {
  const room = space(t);
  const a = dots(),
    b = dots();
  const A = start(t, a.hooks, { join: room.options() });
  await A.ready;
  const before = new Set(room.sockets);
  const B = start(t, b.hooks, { join: room.options() });
  await B.ready;
  const socket = [...room.sockets].find((s) => !before.has(s))!;
  const heard: unknown[] = [];
  A.on('away', (id) => heard.push(['away', id])).on('back', (id) => heard.push(['back', id]));
  socket.kill();
  await until(() => heard.length === 2, 3000, 'away and back');
  assert.deepEqual(heard, [
    ['away', 2],
    ['back', 2],
  ]);
  assert.equal(B.id, 2);
  a.world.get(1)!.hp = 9;
  await until(() => b.world.get(1)?.hp === 9, 2000, 'state after the resume');
});

test('predict: a follower moves its own member at once and settles on the leader’s state', async (t) => {
  const room = space(t);
  const a = dots(),
    b = dots();
  const A = start(t, a.hooks, { mode: 'predict', join: room.options() });
  await A.ready;
  const B: Session = start(t, b.hooks, { mode: 'predict', join: room.options(), net: 'lag:300' });
  await B.ready;
  await until(() => b.world.has(2), 3000, 'B’s own member in the state');
  const began = performance.now();
  b.local = { dx: 60, dy: 0 };
  // Long before the 300 ms round trip, B already sees its member move.
  await until(() => (b.world.get(2)?.x ?? 0) > 1, 250, 'the prediction');
  assert.ok(performance.now() - began < 250);
  assert.ok((a.world.get(2)?.x ?? 0) < 1, 'the leader has not had the input yet');
  await wait(400);
  b.local = { dx: 0, dy: 0 };
  // Once the leader has applied every input, the prediction and the leader agree.
  await until(
    () => Math.abs((a.world.get(2)?.x ?? 0) - (b.world.get(2)?.x ?? -1)) < 0.01,
    3000,
    'prediction and leader agreeing',
  );
  assert.ok((b.calls.predict ?? 0) > 0);
  assert.ok(a.world.get(2)!.x > 20, 'every input reached the leader: ' + a.world.get(2)!.x);
  assert.equal(B.isLeader(), false);
});

test('an observer gets the leader’s state, but no part in the app: it never joins, and its input is never used', async (t) => {
  const room = space(t);
  const a = dots(),
    o = dots();
  const steered = new Set<number>();
  const control = a.hooks.control!.bind(a.hooks);
  a.hooks.control = (id, input) => {
    steered.add(id);
    control(id, input);
  };
  const A = start(t, a.hooks, { mode: 'predict', join: room.options() });
  await A.ready;
  const O = start(t, o.hooks, { mode: 'predict', join: room.options({ role: 'observer' }) });
  assert.equal(await O.ready, true);
  o.local = { dx: 80, dy: 0 };
  a.local = { dx: 0, dy: 50 };
  await until(() => (o.world.get(1)?.y ?? 0) > 2, 3000, 'the observer drawing the leader');
  await wait(100);
  assert.deepEqual([...a.world.keys()], [1], 'the leader has no member for the observer');
  assert.deepEqual([...o.world.keys()], [1], 'the observer draws only what the leader has');
  assert.equal(o.calls.predict, undefined, 'an observer predicts nothing');
  assert.deepEqual([...steered], [1], 'only the leader’s own input steers anything');
  assert.equal(O.isLeader(), false);
});

test('sync() runs in a sandboxed frame over the bridge: the frame follows the leader, its page keeps the credentials', async (t) => {
  const room = space(t);
  const a = dots(),
    b = dots();
  const A = start(t, a.hooks, { join: room.options(), rate: 40 });
  await A.ready;
  // The frame's page joins the space itself, with the binary lane, and shares it with the frame.
  const host = await spaces.join({ ...room.options({ name: 'Page' }), binary: true });
  t.after(() => host.leave());
  const w = windows();
  t.after(setEnvironment({}));
  asParent(w);
  t.after(spaces.bridge(w.element, host));
  asFrame(w);
  const B = start(t, b.hooks, { join: { via: 'parent' }, rate: 40 });
  assert.equal(await B.ready, true);
  assert.deepEqual([B.id, B.isLeader(), B.net?.name], [host.member.n, false, 'Page']);
  a.local = { dx: 40, dy: 0 };
  b.local = { dx: 0, dy: 40 };
  await until(
    () => (a.world.get(2)?.y ?? 0) > 2 && (b.world.get(1)?.x ?? 0) > 2,
    3000,
    'inputs and state through the bridge',
  );
  assert.ok((B.net?.rtt ?? -1) >= 0);
});

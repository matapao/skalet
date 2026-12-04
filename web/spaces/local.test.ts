// The local space join() gives when the address names no space: one member that leads, loopback on both lanes, and
// shared-state-v1 run in the page with its bounds. The same acts through the test server's shared-state-v1 give the
// same state.
import assert from '../testing/assert.ts';
import { test } from '../testing/runner.ts';
import { setEnvironment } from './env.ts';
import { spaces, type Json, type Space } from './index.ts';
import { boundedJson, STATE_REJECTED } from './shared-state.ts';
import { SpacesServer } from './testing/server.ts';
import { record, until, wait } from './testing/util.ts';

test('join() without a space in the address gives a local space: one participant, the leader, no rules', async (t) => {
  const restore = setEnvironment({
    location: () => ({ href: 'http://app.test/play#level=3', protocol: 'http:', host: 'app.test' }),
  });
  t.after(restore);
  const space = await spaces.join({ name: 'Kari' });
  assert.deepEqual(
    [space.local, space.status, space.leader, space.rules, space.state],
    [true, 'connected', 1, { id: null }, null],
  );
  assert.match(space.id, /^[0-9a-f]{12}$/);
  assert.deepEqual(
    [space.member.n, space.member.name, space.member.role, space.member.kind],
    [1, 'Kari', 'participant', 'person'],
  );
  assert.deepEqual(space.members, [{ ...space.member, connected: true, away: false }]);
  assert.ok(space.binary, 'a local space has the binary lane');
  assert.ok(space.features.includes('bin.v1'));

  const seen = record(space, ['message', 'rejected', 'status', 'closed']);
  space.act({ move: 1 });
  space.send('all', 4, 'nobody hears this');
  space.send('leader', 5, { a: [1, 2] });
  space.send(1, 6, 'to myself');
  space.send(2, 7, 'nobody is 2');
  await until(() => seen.length === 3, 1000, 'the loopback');
  assert.deepEqual(seen, [
    ['rejected', { seq: 1, code: 'forbidden', message: 'This space has no rules to act on.', action: { move: 1 } }],
    ['message', 1, 5, { a: [1, 2] }],
    ['message', 1, 6, 'to myself'],
  ]);

  const bytes: unknown[] = [];
  space.binary.on('message', (from, channel, b, reliable) => bytes.push([from, channel, [...b], reliable]));
  space.binary.send('leader', 16, Uint8Array.of(1, 2));
  space.binary.stream(1, 17, new Uint16Array([0x0403]));
  space.binary.send('all', 18, Uint8Array.of(9));
  space.binary.send('rules', 19, Uint8Array.of(9));
  await until(() => bytes.length === 2, 1000, 'the binary loopback');
  await wait(10);
  assert.deepEqual(bytes, [
    [1, 16, [1, 2], true],
    [1, 17, [3, 4], false],
  ]);
  // One frame each way: out, the four messages, reliable first; back, the two to the leader and to 1.
  assert.deepEqual(space.binary.stats, { framesIn: 1, framesOut: 1, bytesIn: 11, bytesOut: 19, dropped: 0 });

  const time = await space.time();
  assert.ok(Math.abs(time.time - Date.now()) < 50);
  assert.equal(time.rtt, 0);
  // As Skalet's: an act no rules took leaves the ack where it was.
  assert.deepEqual(await space.resync(), { tick: 0, ack: 0, members: space.members, state: null });
  await space.leave();
  assert.equal(space.status, 'disconnected');
  assert.deepEqual(seen.slice(3), [
    ['status', 'disconnected'],
    ['closed', { reason: 'left', message: 'This member left.', code: 0 }],
  ]);
  await assert.rejects(space.time(), /has ended/);
});

test('shared-state-v1 in a local space: the value is the member’s, its key order kept, published on the next tick', async () => {
  const space = await spaces.join({ link: 'http://app.test/', rules: 'shared-state-v1' });
  const seen = record(space, ['state', 'rejected']);
  assert.deepEqual(space.state, {});
  space.act({ b: 1, a: { d: 2, c: 3 } });
  space.act({ z: 0, y: 1 }); // the same tick: one state, with the last value
  await until(() => seen.length === 1, 1000, 'a state');
  const id = space.member.id;
  assert.deepEqual(seen[0], ['state', { [id]: { z: 0, y: 1 } }, { tick: 1, ack: 2 }]);
  assert.deepEqual(Object.keys((space.state as Record<string, Record<string, Json>>)[id] ?? {}), ['z', 'y']);
  space.act({ b: 1, a: 2 });
  await until(() => seen.length === 2, 1000, 'another state');
  assert.deepEqual(Object.keys((space.state as Record<string, Record<string, Json>>)[id] ?? {}), ['b', 'a']);

  let deep: Json = 1;
  for (let i = 0; i < 9; i++) deep = [deep];
  space.act(deep);
  space.act({ long: 'x'.repeat(2049) });
  // Each refusal, then the state as it stands, as Skalet sends them.
  await until(() => seen.length === 6, 1000, 'two rejections');
  assert.deepEqual(
    seen.slice(2).map((s) => (s[0] === 'rejected' ? (s[1] as { code: string; message: string }).message : s[0])),
    [STATE_REJECTED, 'state', STATE_REJECTED, 'state'],
  );
  // A rejected value leaves the state as it was.
  assert.deepEqual(space.state, { [id]: { b: 1, a: 2 } });
  await space.leave();

  const tight = await spaces.join({ link: 'http://app.test/', rules: 'shared-state-v1', stateChars: 10 });
  const out = record(tight, ['state', 'rejected']);
  tight.act('12345678'); // "12345678" is 10 units
  tight.act('123456789');
  await until(() => out.length === 3, 1000, 'a rejection and two states');
  assert.deepEqual(
    out.map((e) => e[0] as string).sort((x, y) => x.localeCompare(y)),
    ['rejected', 'state', 'state'],
  );
  await tight.leave();
  await assert.rejects(
    spaces.join({ link: 'http://app.test/', rules: 'chess-v1' as 'shared-state-v1' }),
    /rules are null or/,
  );
  await assert.rejects(spaces.join({ link: 'http://app.test/', stateChars: 70_000 }), /stateChars/);
});

test('boundedJson holds its bounds: depth 8 below the root, 256 values, strings of 2048, keys of 128', () => {
  const nest = (n: number): unknown => (n === 0 ? 0 : [nest(n - 1)]);
  assert.equal(boundedJson(nest(8)), true);
  assert.equal(boundedJson(nest(9)), false);
  assert.equal(boundedJson(Array.from({ length: 255 }, () => 0)), true, '255 items and the array: 256 values');
  assert.equal(boundedJson(Array.from({ length: 256 }, () => 0)), false);
  assert.equal(boundedJson('x'.repeat(2048)), true);
  assert.equal(boundedJson('x'.repeat(2049)), false);
  assert.equal(boundedJson({ ['k'.repeat(128)]: 1 }), true);
  assert.equal(boundedJson({ ['k'.repeat(129)]: 1 }), false);
  // eslint-disable-next-line no-sparse-arrays -- a hole is what this checks
  assert.equal(boundedJson([1, , 3]), false, 'holes');
  assert.equal(boundedJson(new Date()), false);
  assert.equal(boundedJson(Object.create(null) as object), true);
  assert.equal(boundedJson(Number.POSITIVE_INFINITY), false);
  assert.equal(
    boundedJson(() => 1),
    false,
  );
});

test('shared-state-v1 gives the same state in the page and through Skalet', async (t) => {
  const server = new SpacesServer({ tickMs: 5 });
  t.after(() => server.stop());
  const opened = server.open({ rules: 'shared-state-v1' });
  const remote = await spaces.join({ link: opened.link, WebSocket: server.WebSocket });
  const local = await spaces.join({ link: 'http://app.test/', rules: 'shared-state-v1' });
  t.after(async () => {
    await remote.leave();
    await local.leave();
  });
  const run = async (space: Space) => {
    const out: unknown[] = [];
    space.on('state', (state) => out.push(Object.values(state as Record<string, Json>)));
    space.on('rejected', (r) => out.push(r.code + ': ' + r.message));
    for (const action of [{ q: 1, p: [true, null] }, 'x'.repeat(3000), { é: 'ü', n: -0.5 }, [[[[[[[[[[1]]]]]]]]]]]) {
      space.act(action);
      await until(() => out.length > 0, 1000, 'an answer');
      await wait(15);
    }
    return out;
  };
  assert.deepEqual(await run(remote), await run(local));
});

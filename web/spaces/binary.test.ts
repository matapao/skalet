// The binary lane over the test server: routing to everyone else, the leader, one member or the rules, each message
// tagged with its sender; one frame per task, reliable messages first, cut past 64 KiB; an away member's reliable
// queue and its missed unreliable messages; drops behind a backlog; and order across both lanes.
import assert from '../testing/assert.ts';
import { test, type TestContext } from '../testing/runner.ts';
import { spaces, type Space } from './index.ts';
import { SpacesServer } from './testing/server.ts';
import { binaries, newest, until, wait } from './testing/util.ts';

async function setup(t: TestContext, count: number) {
  const server = new SpacesServer({ tickMs: 10 });
  t.after(() => server.stop());
  const opened = server.open({ binary: true });
  const members: Space[] = [];
  const heard: unknown[][][] = [];
  for (let i = 0; i < count; i++) {
    const space = await spaces.join({
      link: opened.link,
      WebSocket: server.WebSocket,
      binary: true,
      name: 'M' + (i + 1),
    });
    t.after(() => space.leave());
    const log: unknown[][] = [];
    space.binary?.on('message', (from, channel, bytes, reliable) =>
      log.push(['bin', from, channel, [...bytes], reliable]),
    );
    space.on('message', (from, channel, data) => log.push(['json', from, channel, data]));
    members.push(space);
    heard.push(log);
  }
  await until(() => members.every((m) => m.members.length === count), 1000, 'everyone in');
  return { server, opened, members, heard };
}

const lane = (space: Space | undefined) => {
  const b = space?.binary;
  assert.ok(b, 'the binary lane');
  return b;
};

test('messages go to everyone else, the leader, one member or the rules, tagged with the sender', async (t) => {
  const { server, members, heard } = await setup(t, 3);
  const [a, b, c] = members.map(lane);
  const socketA = [...server.sockets][0];
  assert.ok(a && b && c && socketA);
  a.send('all', 16, Uint8Array.of(1));
  a.stream('all', 17, Uint8Array.of(2));
  a.send(2, 18, Uint8Array.of(3));
  await until(() => (heard[1]?.length ?? 0) === 3 && (heard[2]?.length ?? 0) === 2, 1000, 'A’s messages');
  // One frame from A, reliable first: channel, peer (0 all, 2), lenflags (len × 2, + 1 when unreliable), payload.
  assert.deepEqual(
    binaries(socketA.sent).map((f) => [...f]),
    [[0, 16, 0, 2, 1, 18, 2, 2, 3, 17, 0, 3, 2]],
  );
  assert.deepEqual(heard[1], [
    ['bin', 1, 16, [1], true],
    ['bin', 1, 18, [3], true],
    ['bin', 1, 17, [2], false],
  ]);
  assert.deepEqual(heard[2], [
    ['bin', 1, 16, [1], true],
    ['bin', 1, 17, [2], false],
  ]);
  // And B got them as one frame, each tagged with A's n.
  const socketB = [...server.sockets][1];
  assert.deepEqual(
    binaries(socketB?.received ?? []).map((f) => [...f]),
    [[0, 16, 1, 2, 1, 18, 1, 2, 3, 17, 1, 3, 2]],
  );

  b.send('leader', 20, Uint8Array.of(4));
  c.send('rules', 21, Uint8Array.of(5));
  c.send(3, 22, Uint8Array.of(6)); // to itself: it comes back
  a.send('leader', 23, Uint8Array.of(7)); // the leader to the leader: itself
  await until(() => heard[0]?.length === 2 && heard[2]?.length === 3, 1000, 'the rest');
  await wait(20);
  assert.deepEqual(heard[0], [
    ['bin', 2, 20, [4], true],
    ['bin', 1, 23, [7], true],
  ]);
  assert.deepEqual(heard[2]?.at(-1), ['bin', 3, 22, [6], true]);
  assert.equal(heard[1]?.length, 3, 'nothing for B from the rest');
});

test('an away member misses unreliable and JSON messages, and gets the reliable ones, in order, when back', async (t) => {
  const { server, members, heard } = await setup(t, 2);
  const [a, b] = members;
  assert.ok(a && b);
  [...server.sockets][1]?.kill();
  await until(() => a.members[1]?.away === true, 1000, 'B away');
  lane(a).send(2, 30, Uint8Array.of(1));
  lane(a).stream(2, 31, Uint8Array.of(2));
  a.send(2, 32, 'while you were away');
  lane(a).send('all', 33, Uint8Array.of(3));
  await until(() => b.status === 'connected' && (heard[1]?.length ?? 0) >= 2, 3000, 'B back');
  await wait(20);
  assert.deepEqual(heard[1], [
    ['bin', 1, 30, [1], true],
    ['bin', 1, 33, [3], true],
  ]);
});

test('unreliable messages are dropped behind a backlog: at Skalet for its receiver, and in the page for its own socket', async (t) => {
  const { server, members, heard } = await setup(t, 2);
  const [a] = members;
  const conn = [...server.conns].find((c) => c.member?.n === 2);
  assert.ok(a && conn);
  conn.end.buffered = 20_000;
  lane(a).stream(2, 40, Uint8Array.of(1));
  lane(a).send(2, 41, Uint8Array.of(2));
  await until(() => heard[1]?.length === 1, 1000, 'the reliable one');
  assert.deepEqual(heard[1], [['bin', 1, 41, [2], true]]);
  assert.equal(server.dropped, 1);
  conn.end.buffered = 0;

  const socketA = newest(new Set([...server.sockets].slice(0, 1)));
  (socketA as { bufferedAmount: number }).bufferedAmount = 20_000;
  const framesBefore = binaries(socketA.sent).length;
  lane(a).stream(2, 42, Uint8Array.of(3));
  lane(a).stream(2, 43, Uint8Array.of(4));
  await wait(10);
  assert.equal(binaries(socketA.sent).length, framesBefore, 'nothing went out');
  assert.equal(lane(a).stats.dropped, 2);
  lane(a).send(2, 44, Uint8Array.of(5));
  await until(() => heard[1]?.length === 2, 1000, 'reliable still goes');
});

test('a batch over 64 KiB is cut between messages; every message arrives in order', async (t) => {
  const { server, members, heard } = await setup(t, 2);
  const [a] = members;
  const socketA = [...server.sockets][0];
  assert.ok(a && socketA);
  for (let i = 0; i < 3; i++) lane(a).send(2, 50 + i, new Uint8Array(30_000).fill(i));
  await until(() => heard[1]?.length === 3, 1000, 'three big messages');
  assert.deepEqual(
    binaries(socketA.sent).map((f) => f.length),
    [1 + 2 * (2 + 3 + 30_000), 1 + 2 + 3 + 30_000],
  );
  assert.deepEqual(
    heard[1]?.map((m) => [m[2], (m[3] as number[]).length, (m[3] as number[])[0]]),
    [
      [50, 30_000, 0],
      [51, 30_000, 1],
      [52, 30_000, 2],
    ],
  );
});

test('what one member sends reaches the others in the order sent, across both lanes', async (t) => {
  const { members, heard } = await setup(t, 2);
  const [a] = members;
  assert.ok(a);
  lane(a).send(2, 60, Uint8Array.of(1));
  a.send(2, 61, 'between');
  lane(a).send(2, 62, Uint8Array.of(2));
  a.send('all', 63, 'last');
  await until(() => heard[1]?.length === 4, 1000, 'all four');
  assert.deepEqual(heard[1], [
    ['bin', 1, 60, [1], true],
    ['json', 1, 61, 'between'],
    ['bin', 1, 62, [2], true],
    ['json', 1, 63, 'last'],
  ]);
});

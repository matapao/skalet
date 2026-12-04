// join() over the network against the test server: the hello as it is on the wire, the features and subprotocols it
// negotiates, the credentials (invite, ticket, a refused one), what a member sees of the others joining and leaving,
// and the checks on names.
import assert from '../testing/assert.ts';
import { test, type TestContext } from '../testing/runner.ts';
import { spaces, SpaceError, type JoinOptions, type Space } from './index.ts';
import { SpacesServer, type OpenRequest } from './testing/server.ts';
import { newest, record, texts, until } from './testing/util.ts';

function setup(t: TestContext, open: OpenRequest = {}) {
  const server = new SpacesServer({ tickMs: 10 });
  t.after(() => server.stop());
  const opened = server.open(open);
  const joined: Space[] = [];
  const join = async (options: JoinOptions = {}) => {
    const space = await spaces.join({ link: opened.link, WebSocket: server.WebSocket, ...options });
    joined.push(space);
    return space;
  };
  t.after(async () => {
    for (const space of joined) await space.leave();
  });
  return { server, opened, join };
}

test('the hello carries the link’s invite, the features and the client; its result and the first state come before join() resolves', async (t) => {
  const { server, opened, join } = setup(t, { rules: 'shared-state-v1' });
  const space = await join({ name: 'Kari' });
  const socket = newest(server.sockets);
  // nosemgrep: javascript.lang.security.detect-insecure-websocket.detect-insecure-websocket -- a test: the address a plain HTTP page connects to
  assert.equal(socket.url, 'ws://app.test/.skalet/spaces');
  assert.equal(socket.protocol, 'skalet.spaces.v1.json');
  assert.deepEqual(texts(socket.sent)[0], {
    jsonrpc: '2.0',
    id: 1,
    method: 'space.hello',
    params: {
      protocol: 1,
      space: opened.space,
      credential: { invite: opened.invite, name: 'Kari', role: 'participant' },
      features: ['members.v1', 'state.v1', 'leader.v1', 'time.v1', 'handover.v1', 'proof.v1'],
      client: { name: 'skalet-spaces', version: '0.1.0' },
    },
  });
  const [result, state] = texts(socket.received);
  assert.equal(result?.id, 1);
  assert.equal(state?.method, 'space.state');
  assert.deepEqual(
    [space.id, space.local, space.status, space.member.n, space.member.name, space.member.role, space.member.kind],
    [opened.space, false, 'connected', 1, 'Kari', 'participant', 'person'],
  );
  assert.match(space.member.id, /^[0-9a-f-]{36}$/);
  assert.deepEqual([...space.features].sort(), ['leader.v1', 'members.v1', 'state.v1', 'time.v1']);
  assert.deepEqual(
    [space.leader, space.rules, space.state, space.binary],
    [1, { id: 'shared-state-v1' }, {}, undefined],
  );
  assert.deepEqual(space.limits, { jsonBytes: 16384, binaryBytes: 1048576, messagesPerSecond: 60 });
  assert.deepEqual(space.members, [{ ...space.member, connected: true, away: false }]);
  assert.equal('binary' in space, false, 'no binary lane without bin.v1');
});

test('binary asks for both subprotocols and bin.v1; the lane is there only when Skalet turned it on', async (t) => {
  const { server, join } = setup(t, { binary: true });
  const space = await join({ binary: true, features: ['state.delta.v1', 'made-up.v9'] });
  const socket = newest(server.sockets);
  assert.equal(socket.protocol, 'skalet.spaces.v1.bin');
  const hello = texts(socket.sent)[0]?.params as { features: string[] };
  assert.deepEqual(hello.features, [
    'members.v1',
    'state.v1',
    'leader.v1',
    'time.v1',
    'handover.v1',
    'proof.v1',
    'bin.v1',
    'state.delta.v1',
    'made-up.v9',
  ]);
  // The server has no deltas and knows no made-up.v9: the client uses only what the result lists.
  assert.deepEqual([...space.features].sort(), ['bin.v1', 'leader.v1', 'members.v1', 'state.v1', 'time.v1']);
  assert.ok(space.binary);

  // A space opened without the binary lane: the socket may be .bin, but bin.v1 stays off, and so does the lane.
  const plain = setup(t, { binary: false });
  const other = await plain.join({ binary: true });
  assert.equal(other.features.includes('bin.v1'), false);
  assert.equal(other.binary, undefined);
});

test('a ticket joins once, with the name and role it was made for', async (t) => {
  const { server, opened } = setup(t);
  const ticket = server.ticket(opened.space, 'Ola', 'observer');
  const link = 'http://app.test/#skalet.space=' + opened.space + '&skalet.ticket=' + ticket;
  const space = await spaces.join({ link, WebSocket: server.WebSocket, name: 'ignored' });
  t.after(() => space.leave());
  assert.deepEqual(texts(newest(server.sockets).sent)[0]?.params, {
    protocol: 1,
    space: opened.space,
    credential: { ticket },
    features: ['members.v1', 'state.v1', 'leader.v1', 'time.v1', 'handover.v1', 'proof.v1'],
    client: { name: 'skalet-spaces', version: '0.1.0' },
  });
  assert.deepEqual([space.member.name, space.member.role], ['Ola', 'observer']);
  // An observer alone: no participant has led yet.
  assert.equal(space.leader, null);
  await assert.rejects(spaces.join({ link, WebSocket: server.WebSocket }), (error: unknown) => {
    assert.ok(error instanceof SpaceError);
    assert.deepEqual([error.code, error.rpc], ['expired', -32011]);
    return true;
  });
});

test('Skalet’s refusals reject join(): a wrong invite, other rules than expected, a full space, a closed one', async (t) => {
  const { server, opened, join } = setup(t, { rules: 'shared-state-v1', members: { participants: 1, observers: 0 } });
  const refused = async (options: JoinOptions, code: string, rpc: number) =>
    assert.rejects(spaces.join({ WebSocket: server.WebSocket, link: opened.link, ...options }), (error: unknown) => {
      assert.ok(error instanceof SpaceError, String(error));
      assert.deepEqual([error.code, error.rpc], [code, rpc]);
      return true;
    });
  await refused({ link: 'http://app.test/#skalet.space=' + opened.space + '&skalet.invite=wrong' }, 'expired', -32011);
  await refused({ expect: { rules: 'other-rules-v1' } }, 'protocol', -32010);
  const first = await join({ expect: { rules: 'shared-state-v1' } });
  assert.equal(first.member.n, 1);
  await refused({}, 'full', -32012);
  await refused({ role: 'observer' }, 'full', -32012);
  server.close(opened.space);
  await refused({}, 'expired', -32011); // a space that closed is gone, as its link is
  // Before a member is held, an error ends the connection: every refused socket is gone.
  await until(() => server.sockets.size === 0, 1000, 'the refused sockets closing');
});

test('names and roles are checked before anything is sent; a link without a space id is refused', async (t) => {
  const { server, join } = setup(t);
  await assert.rejects(join({ name: '' }), /a name is 1 to 24 characters/);
  await assert.rejects(join({ name: 'x'.repeat(25) }), /a name is 1 to 24 characters/);
  await assert.rejects(join({ role: 'host' as 'participant' }), /a role is 'participant' or 'observer'/);
  const space = await join({ name: '🎈'.repeat(24) });
  assert.equal(space.member.name, '🎈'.repeat(24));
  await assert.rejects(
    spaces.join({ link: 'http://app.test/#skalet.space=nope', WebSocket: server.WebSocket }),
    /no valid space/,
  );
  await assert.rejects(
    spaces.join({ link: 'http://app.test/#skalet.space=0123456789ab', WebSocket: server.WebSocket }),
    /no invite or ticket/,
  );
  const unnamed = await join();
  assert.equal(unnamed.member.name, 'Guest');
});

test('members joining and leaving reach the others as members events; the first participant leads, and the next takes over', async (t) => {
  const { join } = setup(t);
  const a = await join({ name: 'A' });
  const seen = record(a, ['members', 'leader']);
  const b = await join({ name: 'B' });
  const c = await join({ name: 'C', role: 'observer' });
  await until(() => a.members.length === 3, 1000, 'three members');
  assert.deepEqual(
    a.members.map((m) => [m.n, m.name, m.role, m.connected, m.away]),
    [
      [1, 'A', 'participant', true, false],
      [2, 'B', 'participant', true, false],
      [3, 'C', 'observer', true, false],
    ],
  );
  assert.deepEqual([b.leader, c.leader], [1, 1]);
  await a.leave();
  await until(() => b.leader === 2 && c.leader === 2, 1000, 'B leading');
  assert.deepEqual(
    b.members.map((m) => m.name),
    ['B', 'C'],
  );
  assert.deepEqual(seen.filter(([name]) => name === 'members').length, 2);
  // A new member takes the lowest number free.
  const d = await join({ name: 'D' });
  assert.equal(d.member.n, 1);
  assert.equal(d.leader, 2);
});

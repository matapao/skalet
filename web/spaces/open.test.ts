// spaces.open() and spaces.info(), the HTTP side on the page's own front: the body open() posts, the link it gives and
// joining it, info() with this page's credential in the Authorization header, the frame's secret on an owner front, and
// Skalet's refusals.
import assert from '../testing/assert.ts';
import { test } from '../testing/runner.ts';
import { setEnvironment, type FetchLike } from './env.ts';
import { spaces, SpaceError } from './index.ts';
import { SpacesServer } from './testing/server.ts';
import { memoryStorage } from './testing/util.ts';

test('open() posts the space to /.skalet/spaces and gives its link; info() asks about it with the page’s credential', async (t) => {
  const server = new SpacesServer();
  t.after(() => server.stop());
  const calls: { url: string; method: string; headers: Record<string, string>; body?: string }[] = [];
  const fetch: FetchLike = (url, init) => {
    calls.push({
      url,
      method: init.method,
      headers: init.headers,
      ...(init.body !== undefined ? { body: init.body } : {}),
    });
    return server.fetch(url, init);
  };
  const storage = memoryStorage();
  t.after(
    setEnvironment({
      fetch: () => fetch,
      storage: () => storage,
      location: () => ({ href: 'http://app.test/owner', protocol: 'http:', host: 'app.test' }),
    }),
  );
  const opened = await spaces.open({
    rules: 'shared-state-v1',
    listener: 'guests',
    members: { participants: 2 },
    code: true,
    binary: true,
    graceSeconds: 30,
  });
  assert.deepEqual(calls[0], {
    url: '/.skalet/spaces',
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({
      rules: 'shared-state-v1',
      listener: 'guests',
      members: { participants: 2 },
      code: true,
      binary: true,
      graceSeconds: 30,
    }),
  });
  assert.match(opened.space, /^[0-9a-f]{12}$/);
  assert.equal(opened.code, 'ABCD');
  assert.ok(opened.link.includes('#skalet.space=' + opened.space + '&skalet.invite='));

  // With the invite from the link, before joining; then with the resume token the join left in storage.
  const before = await spaces.info({ link: opened.link });
  assert.deepEqual(before, {
    space: opened.space,
    rules: { id: 'shared-state-v1' },
    members: [],
    listener: 'main',
    code: 'ABCD',
  });
  const invite = new URLSearchParams(opened.link.split('#')[1]).get('skalet.invite');
  assert.equal(calls[1]?.headers.authorization, 'Bearer ' + invite);
  assert.equal(calls[1]?.url, '/.skalet/spaces/' + opened.space);
  const space = await spaces.join({ link: opened.link, WebSocket: server.WebSocket, name: 'Kari' });
  t.after(() => space.leave());
  const after = await spaces.info({ link: opened.link });
  assert.deepEqual(
    after.members.map((m) => m.name),
    ['Kari'],
  );
  assert.equal(calls[2]?.headers.authorization, 'Bearer ' + storage.getItem('skalet.space.' + opened.space));
  assert.equal(calls[2]?.headers['x-skalet-frame'], undefined);

  // On an owner front, the secret the launcher's frame keeps for the tab goes with what the page opens.
  storage.setItem('skalet-frame', 'FRAMESECRET');
  await spaces.open({ rules: 'shared-state-v1', listener: 'guests' });
  assert.equal(calls.at(-1)?.headers['x-skalet-frame'], 'FRAMESECRET');

  await assert.rejects(spaces.open({ listener: '' }), /needs the listener/);
  await assert.rejects(spaces.open({ rules: 'chess-v1', listener: 'guests' }), (error: unknown) => {
    assert.ok(error instanceof SpaceError);
    assert.deepEqual([error.code, error.message], ['invalid-params', 'Send rules and a listener.']);
    return true;
  });
  const wrong = 'http://app.test/#skalet.space=' + opened.space + '&skalet.invite=nope';
  storage.items.clear();
  await assert.rejects(spaces.info({ link: wrong }), {
    name: 'SpaceError',
    code: 'closed',
    message: 'No such space here, or not for this credential.',
  });
  await assert.rejects(spaces.info({ link: 'http://app.test/' }), /names no space/);
});

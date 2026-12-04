import assert from '../testing/assert.ts';
import test from '../testing/runner.ts';
import { connections } from './index.ts';

const mail = { id: 'work-mail', kind: 'http', url: 'https://mail.example/mcp', tools: [], enabled: false, revision: 'r1', app: 'notes' };

test('a page adds, changes and signs in its own connections through its own listener, and hears Skalet’s reason', async (t) => {
  const sent: { url: string; body?: unknown }[] = [];
  let signedIn = false;
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit = {}) => {
    assert.equal(init.redirect, 'error');
    sent.push({ url, ...(init.body ? { body: JSON.parse(init.body as string) as unknown } : {}) });
    if (!init.method) {
      const listed = sent.filter((s) => s.url === '/.skalet/host/connections').length;
      signedIn = listed >= 3;
      return Response.json({ connections: [{ ...mail, hasSignIn: signedIn, signingIn: !signedIn }] });
    }
    if (url.endsWith('/sign-in')) return Response.json({ url: 'https://mail.example/authorize?state=s' });
    if (url.endsWith('/home-mail')) return Response.json({ error: 'This connection is the owner’s.' }, { status: 404 });
    if (url.endsWith('/rules') || url.endsWith('/work-mail')) return new Response(null, { status: 204 });
    if (url.endsWith('/bearer')) return Response.json({ ...mail, hasBearer: true, revision: 'r2' });
    return Response.json(mail);
  });
  assert.equal((await connections.add({ id: 'work-mail', kind: 'http', url: mail.url })).app, 'notes');
  await connections.change('work-mail', 'r1', 'enable');
  await connections.rule('work-mail', 'r1', 'send', 'ask');
  await connections.rules('work-mail', 'r1', { rules: { read: 'on' }, default: 'off' });
  assert.equal((await connections.bearer('work-mail', 'r1', 'token-2')).hasBearer, true);
  await connections.update('books', 'r1', { name: 'Books' });
  await connections.client('work-mail', 'r1', { clientId: 'mine' });
  assert.equal(await connections.signIn('work-mail', 'r1'), 'https://mail.example/authorize?state=s');
  assert.equal((await connections.signedIn('work-mail', { every: 1 })).hasSignIn, true);
  await assert.rejects(connections.change('home-mail', 'r1', 'disable'), (e: Error & { status?: number }) => {
    assert.equal(e.message, 'This connection is the owner’s.');
    assert.equal(e.status, 404);
    return true;
  });
  assert.deepEqual(sent.slice(0, 8), [
    { url: '/.skalet/host/connections', body: { id: 'work-mail', kind: 'http', url: mail.url } },
    { url: '/.skalet/host/connections/work-mail', body: { revision: 'r1', action: 'enable' } },
    { url: '/.skalet/host/connections/work-mail/rules', body: { revision: 'r1', rules: { send: 'ask' } } },
    { url: '/.skalet/host/connections/work-mail/rules', body: { revision: 'r1', rules: { read: 'on' }, default: 'off' } },
    { url: '/.skalet/host/connections/work-mail/bearer', body: { revision: 'r1', bearer: 'token-2' } },
    { url: '/.skalet/host/connections/books/update', body: { revision: 'r1', api: { name: 'Books' } } },
    { url: '/.skalet/host/connections/work-mail/client', body: { revision: 'r1', redirectHost: '127.0.0.1', clientId: 'mine' } },
    { url: '/.skalet/host/connections/work-mail/sign-in', body: { revision: 'r1' } },
  ]);
});

test('a page stops waiting for a sign-in when it is told to, when it ends without a token, or the connection is gone', async (t) => {
  let gone = false;
  let state: Record<string, unknown> = { signingIn: true };
  t.mock.method(globalThis, 'fetch', async () => Response.json({ connections: gone ? [] : [{ ...mail, hasSignIn: false, ...state }] }));
  const stop = new AbortController();
  const waiting = connections.signedIn('work-mail', { signal: stop.signal, every: 50 });
  stop.abort(new Error('closed'));
  await assert.rejects(waiting, /closed/);
  state = { signInError: 'The provider ended the sign-in: access_denied.' };
  await assert.rejects(connections.signedIn('work-mail', { every: 1 }), /access_denied/);
  state = { hasSignIn: true, signInError: 'The sign-in was not completed.' };
  await assert.rejects(connections.signedIn('work-mail', { every: 1 }), /not completed/);
  state = {};
  await assert.rejects(connections.signedIn('work-mail', { every: 1 }), /without a token/);
  gone = true;
  await assert.rejects(connections.signedIn('work-mail', { every: 1 }), /no connection work-mail/);
});

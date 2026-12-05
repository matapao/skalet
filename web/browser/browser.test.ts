import assert from '../testing/assert.ts';
import test from '../testing/runner.ts';
import { connectors, held, listeners, loadState, resources, runSession, saveState, sessionInfo, folderFiles, removeFolder } from './index.ts';

test('the browser uses its own listener for state, connectors and sessions, with its frame’s secret', async (t) => {
  const requests: string[] = [];
  sessionStorage.setItem('skalet-frame', 'FRAMESECRET');
  t.after(() => sessionStorage.removeItem('skalet-frame'));
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    const headers = new Headers(init.headers);
    requests.push(url);
    assert.equal(headers.get('x-skalet-frame'), 'FRAMESECRET');
    assert.equal(headers.has('authorization'), false);
    assert.equal(headers.has('x-skalet-app'), false);
    assert.equal(init.redirect, 'error');
    if (init.method === 'PUT') {
      assert.equal(headers.get('if-match'), '"first"');
      assert.equal(init.body, '{"name":"Desk"}');
      return new Response(null, { status: 204, headers: { etag: '"second"' } });
    }
    if (url.endsWith('/state')) return Response.json(null, { headers: { etag: '"first"' } });
    if (url.endsWith('/connectors')) return Response.json({ tools: [] });
    return Response.json({ isolatedRunnerAvailable: false, problem: 'Offline', runtimes: ['codex'], tools: [] });
  });
  const loaded = await loadState();
  assert.equal(loaded.value, null);
  assert.equal(await saveState({ name: 'Desk' }, loaded.revision), '"second"');
  assert.deepEqual(await connectors.list(), []);
  assert.equal((await sessionInfo()).isolatedRunnerAvailable, false);
  assert.deepEqual(
    requests,
    ['state', 'state', 'connectors', 'session'].map((name) => '/.skalet/host/' + name),
  );
});

test('the browser reports a stale edit and never retries it over the other window’s revision', async (t) => {
  const writes = t.mock.method(globalThis, 'fetch', async () => new Response(null, { status: 412 }));
  await assert.rejects(saveState({ name: 'Second edit' }, '"old"'), /another window/);
  assert.equal(writes.mock.callCount(), 1);
});

test('the page reaches its granted folders and addresses through its own listener', async (t) => {
  const sent: { url: string; init: RequestInit }[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit = {}) => {
    sent.push({ url, init });
    const headers = new Headers(init.headers);
    assert.equal(headers.has('authorization'), false);
    assert.equal(init.redirect, 'error');
    if (!init.method) return Response.json({ resources: [{ name: 'docs', kind: 'folder', write: true }] });
    if (url.includes('op=fetch')) {
      assert.equal(headers.get('x-skalet-upstream-url'), 'https://pass.example/issue');
      assert.equal(headers.get('x-skalet-upstream-signature'), 'Signature page.1.sample');
      return new Response('slow down', { status: 429, headers: { 'x-skalet-resource-response': '1' } });
    }
    if (url.includes('path=missing')) return new Response('Resource has no owner grant', { status: 403 });
    return new Response('hello', { headers: { 'x-skalet-resource-response': '1' } });
  });
  assert.deepEqual(await resources.list(), [{ name: 'docs', kind: 'folder', write: true }]);
  assert.equal(await (await resources.folder('docs', 'read', 'notes/a.txt')).text(), 'hello');
  const upstream = await resources.fetch('pass', {
    url: 'https://pass.example/issue',
    method: 'POST',
    signature: 'Signature page.1.sample',
    contentType: 'application/json',
    body: '{}',
  });
  assert.equal(upstream.status, 429);
  await assert.rejects(resources.folder('docs', 'read', 'missing'), /no owner grant/);
  assert.deepEqual(
    sent.map(({ url }) => url),
    [
      '/.skalet/host/resources',
      '/.skalet/host/resources?name=docs&op=read&path=notes%2Fa.txt',
      '/.skalet/host/resources?name=pass&op=fetch',
      '/.skalet/host/resources?name=docs&op=read&path=missing',
    ],
  );
});

test('the page reads and writes its named folders through its own listener, and hears Skalet’s reason', async (t) => {
  const sent: { url: string; init: RequestInit }[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit = {}) => {
    sent.push({ url, init });
    assert.equal(new Headers(init.headers).has('authorization'), false);
    assert.equal(init.redirect, 'error');
    if (url.includes('path=.claude')) return Response.json({ error: 'A page writes nothing hidden.' }, { status: 403 });
    if (url.includes('path=missing')) return new Response('Entry unavailable\n', { status: 404 });
    if (url.includes('op=list')) return Response.json([{ name: 'out.md', directory: false }]);
    if (url.includes('op=read')) return new Response('# Result');
    if (url.includes('op=')) return new Response(null, { status: 204 });
    return Response.json({ isolatedRunnerAvailable: true, problem: '', runtimes: ['codex'], tools: [], folders: '/srv/skalet/tasks' });
  });
  assert.deepEqual(await (await folderFiles('report:7', 'list', '.')).json(), [{ name: 'out.md', directory: false }]);
  assert.equal(await (await folderFiles('report:7', 'read', 'out.md')).text(), '# Result');
  assert.equal((await folderFiles('report:7', 'mkdir', 'kept')).status, 204);
  assert.equal((await folderFiles('report:7', 'write', 'kept/mail.pdf', new Blob(['%PDF']))).status, 204);
  await assert.rejects(folderFiles('report:7', 'write', '.claude/settings.json', '{}'), /nothing hidden/);
  await assert.rejects(folderFiles('report:7', 'read', 'missing'), /Entry unavailable/);
  assert.equal((await sessionInfo()).folders, '/srv/skalet/tasks');
  assert.deepEqual(
    sent.map(({ url, init }) => (init.method ?? 'GET') + ' ' + url),
    [
      'GET /.skalet/host/session?folder=report%3A7&op=list&path=.',
      'GET /.skalet/host/session?folder=report%3A7&op=read&path=out.md',
      'POST /.skalet/host/session?folder=report%3A7&op=mkdir&path=kept',
      'POST /.skalet/host/session?folder=report%3A7&op=write&path=kept%2Fmail.pdf',
      'POST /.skalet/host/session?folder=report%3A7&op=write&path=.claude%2Fsettings.json',
      'GET /.skalet/host/session?folder=report%3A7&op=read&path=missing',
      'GET /.skalet/host/session',
    ],
  );
  assert.ok(sent[3]?.init.body instanceof Blob);
});

test('the page removes a named folder by its name alone, with its frame’s secret, and hears why Skalet would not', async (t) => {
  const sent: string[] = [];
  sessionStorage.setItem('skalet-frame', 'FRAMESECRET');
  t.after(() => sessionStorage.removeItem('skalet-frame'));
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit = {}) => {
    sent.push((init.method ?? 'GET') + ' ' + url);
    const headers = new Headers(init.headers);
    assert.equal(headers.get('x-skalet-frame'), 'FRAMESECRET');
    assert.equal(headers.has('authorization'), false);
    assert.equal(init.redirect, 'error');
    assert.equal(init.body, undefined);
    if (url.endsWith('running')) return Response.json({ error: 'A turn is running in this folder: stop it first.' }, { status: 409 });
    if (url.endsWith('gone')) return Response.json({ error: 'This app has no folder by that name.' }, { status: 404 });
    if (url.endsWith('broken')) return new Response(null, { status: 500 });
    return new Response(null, { status: 204 });
  });
  const refused = (status: number, reason: RegExp) => (error: unknown) =>
    error instanceof Error && reason.test(error.message) && Reflect.get(error, 'status') === status;
  assert.equal(await removeFolder('report:7'), undefined);
  await assert.rejects(removeFolder('running'), refused(409, /stop it first/));
  await assert.rejects(removeFolder('gone'), refused(404, /no folder by that name/));
  await assert.rejects(removeFolder('broken'), refused(500, /could not remove the folder/));
  assert.deepEqual(sent, [
    'DELETE /.skalet/host/session?folder=report%3A7',
    'DELETE /.skalet/host/session?folder=running',
    'DELETE /.skalet/host/session?folder=gone',
    'DELETE /.skalet/host/session?folder=broken',
  ]);
});

test('a page hears its turn’s session before the turn ends, and sends its own instructions and graph', async (t) => {
  const graph = {
    entry: 'desk',
    nodes: [
      { id: 'desk', title: 'Front desk', instructions: ['Be brief.'], exports: ['gw___mail__send', 'sales'] },
      { id: 'sales', title: 'Sales', exports: ['label'], run: { runtime: 'codex' as const, model: 'fast' as const } },
    ],
    mostAsks: 2,
  };
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  t.mock.method(globalThis, 'fetch', async (_url: string, init: RequestInit) => {
    assert.deepEqual(JSON.parse(String(init.body)).instructions, ['Answer as the unit.']);
    assert.deepEqual(JSON.parse(String(init.body)).graph, graph);
    assert.equal(JSON.parse(String(init.body)).onEvent, undefined);
    const encoder = new TextEncoder();
    const body = new ReadableStream<Uint8Array>({
      async start(controller) {
        controller.enqueue(encoder.encode('event: session\ndata: {"session":"0b5c"}\n\n'));
        controller.enqueue(encoder.encode('event: ask\ndata: {"id":"r2","node":"region","state":"started","from":"r1"}\n\n'));
        controller.enqueue(encoder.encode('event: tool\ndata: {"id":"t1","name":"gw___mail__send","ok":true,"ask":"r2"}\n\n'));
        await held;
        controller.enqueue(encoder.encode('event: done\ndata: {"ok":true,"text":"Done"}\n\n'));
        controller.close();
      },
    });
    return new Response(body, { headers: { 'content-type': 'text/event-stream' } });
  });
  const heard: string[] = [];
  const heardEvents: string[] = [];
  const result = runSession(
    {
      runtime: 'codex',
      prompt: 'Report',
      instructions: ['Answer as the unit.'],
      graph,
      onEvent: (event, data) =>
        heardEvents.push(event + ':' + String(data.state ?? data.session ?? data.name) + (data.from || data.ask ? '<' + String(data.from ?? data.ask) : '')),
    },
    undefined,
    (session) => {
      heard.push(session);
      release();
    },
  );
  assert.deepEqual(await result, { ok: true, text: 'Done', session: '0b5c' });
  assert.deepEqual(heard, ['0b5c']);
  assert.deepEqual(heardEvents.slice(0, 3), ['session:0b5c', 'ask:started<r1', 'tool:gw___mail__send<r2']);
});

test('a page gives its turn files of its named folder as they are, and hears why Skalet refused one', async (t) => {
  const files = [
    { path: 'kept/mail from the bank.pdf', name: 'Mail from the bank.pdf', type: 'application/pdf' },
    { path: 'scans/receipt.png', type: 'image/png' },
  ];
  const sent: unknown[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    assert.equal(url, '/.skalet/host/session');
    assert.equal(init.method, 'POST');
    const body = JSON.parse(String(init.body)) as { files: unknown };
    sent.push(body);
    if (JSON.stringify(body.files).includes('..')) {
      return Response.json(
        { error: 'A turn is given files of its folder only: "../secret.pdf" isn\'t a clean path below the turn\'s folder.' },
        { status: 400 },
      );
    }
    return new Response('event: done\ndata: {"ok":true,"text":"Paid"}\n\n', { headers: { 'content-type': 'text/event-stream' } });
  });
  const result = await runSession({ runtime: 'codex', prompt: 'Pay the bill.', folder: 'bills', files });
  assert.equal(result.text, 'Paid');
  await assert.rejects(
    runSession({ runtime: 'claude-code', prompt: 'Pay it.', folder: 'bills', files: [{ path: '../secret.pdf' }] }),
    /clean path below the turn's folder/,
  );
  assert.deepEqual(sent, [
    { runtime: 'codex', prompt: 'Pay the bill.', folder: 'bills', files },
    { runtime: 'claude-code', prompt: 'Pay it.', folder: 'bills', files: [{ path: '../secret.pdf' }] },
  ]);
});

test('the page holds, lists, decides and settles its held calls, and learns its listeners', async (t) => {
  const sent: { url: string; body?: unknown }[] = [];
  const call = { id: 'AAAAAAAAAAAAAAAAAAAAAAAAAA', status: 'pending' };
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit = {}) => {
    sent.push({ url, ...(init.body ? { body: JSON.parse(String(init.body)) } : {}) });
    assert.equal(init.redirect, 'error');
    if (url.endsWith('/listeners')) return Response.json({ listeners: { main: 'http://127.0.0.1:4110' } });
    if (!init.method) return Response.json({ calls: [call] });
    assert.equal(new Headers(init.headers).get('content-type'), 'application/json');
    if (url.endsWith('/settle')) return Response.json({ error: 'nothing about this call is uncertain', call }, { status: 409 });
    return Response.json({ call: { ...call, status: url.endsWith('/decision') ? 'sending' : 'pending' } });
  });
  assert.deepEqual(await listeners(), { main: 'http://127.0.0.1:4110' });
  assert.equal((await held.hold({ tool: 'gw___mail__send', arguments: {}, key: 'card:1' })).status, 'pending');
  assert.equal((await held.list({ folder: 'report:7' }))[0]?.id, call.id);
  assert.equal((await held.decide(call.id, 'approve', { sent: { body: 'as shown' } })).status, 'sending');
  await assert.rejects(held.settle(call.id, true), /uncertain/);
  assert.deepEqual(sent, [
    { url: '/.skalet/host/listeners' },
    { url: '/.skalet/host/held', body: { tool: 'gw___mail__send', arguments: {}, key: 'card:1' } },
    { url: '/.skalet/host/held?folder=report%3A7' },
    { url: '/.skalet/host/held/decision', body: { id: call.id, approve: true, sent: { body: 'as shown' } } },
    { url: '/.skalet/host/held/settle', body: { id: call.id, arrived: true } },
  ]);
});

test('a page answers its turn’s functions while the turn runs, knowing which node’s agent called, and offers them without their code', async (t) => {
  let answered: (body: unknown) => void = () => {};
  const answers = new Promise<unknown>((resolve) => (answered = resolve));
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    const body: unknown = JSON.parse(String(init.body));
    if (url.endsWith('/answer')) {
      answered(body);
      return new Response(null, { status: 204 });
    }
    assert.deepEqual((body as { functions: unknown }).functions, [
      { name: 'label_task', description: 'Label a task.', input: { type: 'object' } },
    ]);
    const encoder = new TextEncoder();
    const stream = new ReadableStream<Uint8Array>({
      async start(controller) {
        controller.enqueue(
          encoder.encode('event: call\ndata: {"id":"C1","name":"label_task","arguments":{"label":"Urgent"},"ask":"r1"}\n\n'),
        );
        await answers;
        controller.enqueue(encoder.encode('event: done\ndata: {"ok":true,"text":"Labelled"}\n\n'));
        controller.close();
      },
    });
    return new Response(stream, { headers: { 'content-type': 'text/event-stream' } });
  });
  const result = await runSession({
    runtime: 'codex',
    prompt: 'Label it',
    functions: [
      {
        name: 'label_task',
        description: 'Label a task.',
        input: { type: 'object' },
        answer: (args, _signal, call) => ({ labelled: args.label, by: call?.ask }),
      },
    ],
  });
  assert.deepEqual(await answers, { id: 'C1', result: { labelled: 'Urgent', by: 'r1' } });
  assert.equal(result.text, 'Labelled');
});

// What a connector's MCP App asks of its host, answered as MCP Apps asks: its call's input and exact result once it has
// initialized, a tool it may call (the connector lists it for the app) only once the person says yes, what it reports
// for the model as words alone, messages and links only through the host's own hooks, and its own ui:// resources
// alone. An app registered with skalet/ui for a connector is read from the registry and answered as the connector's
// own. And what an app's resource says of itself: its domains, as the policy its frame is served with. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import { appHtml, fromApp, textOnly, withRegisteredApps, type AppsProvider } from '../src/server/index.js';
import { appCsp, appResourceMeta, MCP_APP_MIME } from '../src/mcp-apps.js';
import { uiRegistry } from '../src/connector-ui.js';

const call = {
  connector: 'tracker',
  tool: 'list_issues',
  uri: 'ui://tracker/issues',
  arguments: { open: true },
  result: { content: [{ type: 'text', text: '2 issues' }] },
};
function provider(
  tools: unknown[] = [
    { name: 'close_issue', _meta: { ui: { visibility: ['app'] } } },
    { name: 'delete_all', _meta: { ui: { visibility: ['model'] } } },
  ],
) {
  const calls: unknown[] = [];
  const reads: string[] = [];
  const p: AppsProvider = {
    tools: () => tools,
    read: async (connector, uri) => {
      reads.push(`${connector} ${uri}`);
      if (uri === 'ui://tracker/broken') throw new Error('gone');
      return {
        contents: [
          {
            uri,
            mimeType: MCP_APP_MIME,
            text: '<p>issues</p>',
            _meta: { ui: { csp: { connectDomains: ['https://api.tracker.example'] } } },
          },
        ],
      };
    },
    call: async (connector, tool, args) => {
      calls.push({ connector, tool, args });
      if (tool === 'close_issue' && (args as { id?: number }).id === 0) throw new Error('no issue 0');
      return { content: [{ type: 'text', text: 'closed' }] };
    },
  };
  return { p, calls, reads };
}
function hooks(answer = true) {
  const sent: Record<string, unknown>[] = [];
  const asked: string[] = [];
  const context: unknown[] = [];
  const called: unknown[] = [];
  return {
    sent,
    asked,
    context,
    called,
    h: {
      ask: async (title: string, message: string) => {
        asked.push(`${title} ${message}`);
        return answer;
      },
      send: (m: Record<string, unknown>) => sent.push(m),
      onModelContext: (c: unknown) => context.push(c),
      onCalled: (c: unknown) => called.push(c),
    },
  };
}

test('an app that initialized hears its call: the input, then the exact result; ping and display mode are answered', async () => {
  const { p } = provider();
  const { h, sent } = hooks();
  await fromApp(call, { jsonrpc: '2.0', method: 'ui/initialize', id: 1 }, p, h);
  assert.equal(sent.length, 0, "initialize is the window's to answer");
  await fromApp(call, { jsonrpc: '2.0', method: 'ui/notifications/initialized' }, p, h);
  assert.deepEqual(sent.splice(0), [
    { jsonrpc: '2.0', method: 'ui/notifications/tool-input', params: { arguments: { open: true } } },
    { jsonrpc: '2.0', method: 'ui/notifications/tool-result', params: call.result },
  ]);
  await fromApp(call, { jsonrpc: '2.0', id: 2, method: 'ping' }, p, h);
  await fromApp(
    call,
    { jsonrpc: '2.0', id: 3, method: 'ui/request-display-mode', params: { mode: 'fullscreen' } },
    p,
    h,
  );
  await fromApp(call, { jsonrpc: '2.0', id: 4, method: 'sampling/createMessage' }, p, h);
  await fromApp(call, { jsonrpc: '2.0', method: 'notifications/unknown' }, p, h);
  assert.deepEqual(sent, [
    { jsonrpc: '2.0', id: 2, result: {} },
    { jsonrpc: '2.0', id: 3, result: { mode: 'inline' } },
    { jsonrpc: '2.0', id: 4, error: { code: -32601, message: 'no method sampling/createMessage' } },
  ]);
});

test("an app calls a tool the connector lists for it once the person says yes, and nothing else; a no, or a failure, is the app's answer", async () => {
  const { p, calls } = provider();
  const yes = hooks(true);
  await fromApp(
    call,
    { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'close_issue', arguments: { id: 7 } } },
    p,
    yes.h,
  );
  assert.deepEqual(yes.asked, ['The tracker app wants to run close_issue with {"id":7}']);
  assert.deepEqual(calls, [{ connector: 'tracker', tool: 'close_issue', args: { id: 7 } }]);
  assert.deepEqual(yes.called, [
    {
      connector: 'tracker',
      tool: 'close_issue',
      arguments: { id: 7 },
      result: { content: [{ type: 'text', text: 'closed' }] },
    },
  ]);
  assert.deepEqual(yes.sent, [{ jsonrpc: '2.0', id: 1, result: { content: [{ type: 'text', text: 'closed' }] } }]);
  await fromApp(call, { jsonrpc: '2.0', id: 2, method: 'tools/call', params: { name: 'delete_all' } }, p, yes.h);
  await fromApp(
    call,
    { jsonrpc: '2.0', id: 3, method: 'tools/call', params: { name: 'close_issue', arguments: { id: 0 } } },
    p,
    yes.h,
  );
  assert.deepEqual(yes.sent.slice(1), [
    { jsonrpc: '2.0', id: 2, error: { code: -32602, message: 'delete_all is not a tool the app may call' } },
    { jsonrpc: '2.0', id: 3, error: { code: -32603, message: 'no issue 0' } },
  ]);
  const no = hooks(false);
  await fromApp(
    call,
    { jsonrpc: '2.0', id: 4, method: 'tools/call', params: { name: 'close_issue', arguments: {} } },
    p,
    no.h,
  );
  assert.deepEqual(no.sent, [{ jsonrpc: '2.0', id: 4, error: { code: -32001, message: 'the person said no' } }]);
  assert.equal(calls.length, 2);
  // a tool the connector stops listing while the person decides is not called
  let listed = true;
  const fickle: AppsProvider = { ...p, tools: () => (listed ? [{ name: 'close_issue' }] : []) };
  const late = hooks(true);
  late.h.ask = async () => {
    listed = false;
    return true;
  };
  await fromApp(call, { jsonrpc: '2.0', id: 5, method: 'tools/call', params: { name: 'close_issue' } }, fickle, late.h);
  assert.deepEqual(late.sent, [
    { jsonrpc: '2.0', id: 5, error: { code: -32602, message: 'close_issue is no longer available to the app' } },
  ]);
  const alone = hooks();
  await fromApp(
    call,
    { jsonrpc: '2.0', id: 6, method: 'tools/call', params: { name: 'close_issue' } },
    undefined,
    alone.h,
  );
  assert.deepEqual(alone.sent, [
    { jsonrpc: '2.0', id: 6, error: { code: -32603, message: 'this host reaches no connectors for apps' } },
  ]);
});

test("what an app reports for the model is words alone; messages and links go only through the host's hooks; it reads its own ui:// alone", async () => {
  const { p, reads } = provider();
  const { h, sent, context } = hooks();
  const content = [
    { type: 'text', text: 'Issue 7 open' },
    { type: 'image', data: 'AAAA', mimeType: 'image/png' },
  ];
  await fromApp(
    call,
    { jsonrpc: '2.0', id: 1, method: 'ui/update-model-context', params: { content, structuredContent: { open: 7 } } },
    p,
    h,
  );
  assert.deepEqual(context, [{ text: 'Issue 7 open', structuredContent: { open: 7 }, leftOut: 1 }]);
  assert.deepEqual(textOnly('not a list'), { text: '', dropped: 0 });
  await fromApp(call, { jsonrpc: '2.0', id: 2, method: 'ui/message', params: { content } }, p, h);
  await fromApp(
    call,
    { jsonrpc: '2.0', id: 3, method: 'ui/open-link', params: { url: 'https://tracker.example/7' } },
    p,
    h,
  );
  const messages: string[] = [];
  const links: string[] = [];
  const withHooks = {
    ...h,
    onMessage: (t: string) => void messages.push(t),
    onOpenLink: (u: string) => void links.push(u),
  };
  await fromApp(call, { jsonrpc: '2.0', id: 4, method: 'ui/message', params: { content } }, p, withHooks);
  await fromApp(
    call,
    { jsonrpc: '2.0', id: 5, method: 'ui/open-link', params: { url: 'https://tracker.example/7' } },
    p,
    withHooks,
  );
  await fromApp(
    call,
    { jsonrpc: '2.0', id: 6, method: 'ui/open-link', params: { url: 'javascript:alert(1)' } },
    p,
    withHooks,
  );
  assert.deepEqual(messages, ['Issue 7 open']);
  assert.deepEqual(links, ['https://tracker.example/7']);
  await fromApp(call, { jsonrpc: '2.0', id: 7, method: 'resources/read', params: { uri: 'ui://tracker/other' } }, p, h);
  await fromApp(call, { jsonrpc: '2.0', id: 8, method: 'resources/read', params: { uri: 'file:///etc/passwd' } }, p, h);
  await fromApp(
    call,
    { jsonrpc: '2.0', id: 9, method: 'resources/read', params: { uri: 'ui://tracker/broken' } },
    p,
    h,
  );
  assert.deepEqual(reads, ['tracker ui://tracker/other', 'tracker ui://tracker/broken']);
  assert.deepEqual(
    sent.map((m) => (m.error as { message?: string } | undefined)?.message ?? 'ok'),
    [
      'ok',
      'this host takes no messages from apps',
      'this host opens no links for apps',
      'ok',
      'ok',
      'this host opens no links for apps',
      'ok',
      'an app reads its own ui:// resources only',
      'gone',
    ],
  );
});

test("an app's HTML comes from its resource as text or base64; one registered with skalet/ui is read from the registry, for its connector alone", async () => {
  const { p, reads } = provider();
  assert.deepEqual(await appHtml(p, 'tracker', 'ui://tracker/issues'), {
    html: '<p>issues</p>',
    mimeType: MCP_APP_MIME,
    meta: { csp: { connectDomains: ['https://api.tracker.example'] } },
  });
  const blob: AppsProvider = {
    ...p,
    read: async (_c, uri) => ({ contents: [{ uri, blob: Buffer.from('<p>b</p>').toString('base64') }] }),
  };
  assert.deepEqual(await appHtml(blob, 'tracker', 'ui://x'), { html: '<p>b</p>', meta: {} });
  await assert.rejects(
    appHtml({ ...p, read: async () => ({}) }, 'tracker', 'ui://none'),
    /tracker has no resource ui:\/\/none/,
  );
  const registry = uiRegistry([
    {
      id: 'board',
      connector: 'tracker',
      kind: 'mcp-app',
      uri: 'ui://host/board',
      html: async () => '<p>board</p>',
      csp: { resourceDomains: ['https://cdn.example'] },
    },
    { id: 'plain', connector: 'tracker', kind: 'mcp-app', uri: 'ui://host/plain', html: () => '<p>plain</p>' },
  ]);
  const both = withRegisteredApps(p, registry);
  assert.deepEqual(await appHtml(both, 'tracker', 'ui://host/board'), {
    html: '<p>board</p>',
    mimeType: MCP_APP_MIME,
    meta: { csp: { resourceDomains: ['https://cdn.example'] } },
  });
  assert.deepEqual((await appHtml(both, 'tracker', 'ui://host/plain')).meta, {});
  reads.length = 0;
  await appHtml(both, 'mail', 'ui://host/board'); // another connector's: its own server is asked
  await appHtml(both, 'tracker', 'ui://tracker/issues');
  assert.deepEqual(reads, ['mail ui://host/board', 'tracker ui://tracker/issues']);
  assert.deepEqual(both.tools('tracker'), p.tools('tracker'));
  assert.deepEqual(await both.call('tracker', 'close_issue', { id: 1 }), {
    content: [{ type: 'text', text: 'closed' }],
  });
});

test("what an app's resource says of itself, as the spec reads it, and the policy its frame is served with", () => {
  assert.deepEqual(
    appResourceMeta({
      ui: {
        csp: { connectDomains: ['https://api.example'], frameDomains: 'not a list' },
        permissions: { camera: {}, microphone: 'yes', geolocation: {} },
        domain: 'app.example',
        prefersBorder: false,
      },
    }),
    {
      csp: { connectDomains: ['https://api.example'] },
      permissions: { camera: {}, geolocation: {} },
      domain: 'app.example',
      prefersBorder: false,
    },
  );
  assert.deepEqual(appResourceMeta(undefined), {});
  assert.deepEqual(appResourceMeta({ ui: [] }), {});
  const declared = {
    connectDomains: ['https://api.example', 'http://plain.example', 'https://*.com', '*'],
    resourceDomains: ['https://*.cdn.example:8443'],
    frameDomains: ['https://maps.example'],
    baseUriDomains: ['https://base.example'],
  };
  const closed = appCsp(declared);
  assert.match(closed, /connect-src 'none'/);
  assert.match(closed, /frame-src 'none'/);
  assert.doesNotMatch(closed, /example/, 'no network unless the host lets the app reach it');
  const open = appCsp(declared, true);
  assert.match(open, /connect-src https:\/\/api\.example;/);
  assert.match(open, /script-src 'unsafe-inline' 'unsafe-eval' blob: https:\/\/\*\.cdn\.example:8443;/);
  assert.match(open, /frame-src https:\/\/maps\.example;/);
  assert.match(open, /base-uri https:\/\/base\.example;/);
  assert.doesNotMatch(open, /plain\.example|\*\.com|connect-src [^;]*\*(?!\.)/);
  assert.match(appCsp(), /^default-src 'none'; .*form-action 'none'$/);
});

// What the window tells an MCP App as its host, in Chromium, in a frame the host made for it: its host context at
// initialize and as it changes (the language, the theme, its frame's width, the host's style variables), the display's
// own answers (ping, the display mode, its size), every other message carried to the host with the frame and the
// document it came from, the host's answers carried back to that document alone, and its teardown before its frame
// goes. All synthetic: apps served here, at frames.localhost.
import { afterAll, test } from 'vitest';
import assert from 'node:assert/strict';
import type { Page } from 'playwright';
import { appPage, testWindow } from './window.js';

const win = await testWindow({ '/app.html': appPage(), '/answers.html': appPage(50) });
afterAll(() => win.close());

/** A frame for an app, as a host makes one: sandboxed without same-origin rights, marked with its id and resource. */
async function frameApp(page: Page, id: string, file = '/app.html') {
  await page.evaluate(
    ({ id, src }) => {
      const frame = document.createElement('iframe');
      frame.setAttribute('data-app-frame', id);
      frame.setAttribute('data-app-resource', `ui://test/${id}`);
      frame.setAttribute('sandbox', 'allow-scripts');
      frame.style.width = '600px';
      frame.src = src;
      document.querySelector('#apps')!.append(frame);
    },
    { id, src: `${win.framesAt}${file}` },
  );
  return win.appIn(page, id);
}

test('an app that initializes is told its host context; the display answers its own, and carries the rest to the host', async () => {
  const page = await win.open({ colorScheme: 'dark' });
  await page.evaluate(() => window.app.frames('nb-NO', { '--font-text-md-size': '15px' }));
  const app = await frameApp(page, 'a');
  const init = await app.evaluate(() => window.init());
  const result = init.result as {
    protocolVersion: string;
    hostInfo: unknown;
    hostContext: Record<string, unknown>;
    hostCapabilities: Record<string, unknown>;
  };
  assert.equal(result.protocolVersion, '2026-01-26');
  assert.deepEqual(result.hostInfo, { name: '@skalet/ui', version: '0.3.0' });
  assert.ok(result.hostCapabilities.serverTools !== undefined);
  assert.deepEqual(
    { ...result.hostContext, timeZone: typeof result.hostContext.timeZone },
    {
      styles: { variables: { '--font-text-md-size': '15px' } },
      theme: 'dark',
      displayMode: 'inline',
      availableDisplayModes: ['inline'],
      containerDimensions: { width: 600, maxHeight: 2000 },
      locale: 'nb-NO',
      timeZone: 'string',
      platform: 'desktop',
    },
  );
  assert.deepEqual((await app.evaluate(() => window.call('ping'))).result, {});
  assert.deepEqual((await app.evaluate(() => window.call('ui/request-display-mode', { mode: 'fullscreen' }))).result, {
    mode: 'inline',
  });
  assert.equal(
    (await app.evaluate(() => window.call('ui/request-display-mode', { mode: 'huge' }))).error?.code,
    -32602,
  );
  await app.evaluate(() => window.tell('ui/notifications/size-changed', { height: 5000 }));
  await page.waitForFunction(
    () => document.querySelector<HTMLElement>('iframe[data-app-frame="a"]')?.style.height === '2000px',
  );
  // a tool call is the host's: it is carried with the frame, the resource and the document's mount, and the host's
  // answer goes back to that document
  const calling = app.evaluate(() => window.call('tools/call', { name: 'close_issue', arguments: { id: 7 } }));
  await page.waitForFunction(() => window.app.asked.some((m) => m.msg.method === 'tools/call'));
  const asked = await page.evaluate(() => window.app.asked);
  assert.deepEqual(
    asked.map((m) => m.msg.method),
    ['ui/initialize', 'ui/notifications/size-changed', 'tools/call'],
    'ping and the display mode are the display alone',
  );
  const tool = asked[2];
  assert.ok(tool);
  assert.equal(tool.frame, 'a');
  assert.equal(tool.resource, 'ui://test/a');
  await page.evaluate(
    (m) => window.app.send('a', 'not its mount', { jsonrpc: '2.0', id: m.msg.id, result: { wrong: true } }),
    tool,
  );
  await page.evaluate(
    (m) => window.app.send('a', m.mount, { jsonrpc: '2.0', id: m.msg.id, result: { content: [] } }),
    tool,
  );
  assert.deepEqual((await calling).result, { content: [] });
  // an app that asks to initialize with what is not the protocol's is told so
  assert.equal((await app.evaluate(() => window.call('ui/initialize', { protocolVersion: 7 }))).error?.code, -32602);
  // an app made for the older protocol is answered in it
  assert.equal(
    ((await app.evaluate(() => window.init('2025-11-21'))).result as { protocolVersion: string }).protocolVersion,
    '2025-11-21',
  );
  await page.close();
});

test('an app hears what changes in its host context: the language, the theme, its width and the style variables', async () => {
  const page = await win.open();
  await page.evaluate(() => window.app.frames());
  const app = await frameApp(page, 'b');
  const told = async (count: number) => {
    await app.waitForFunction(
      (n) => window.said.filter((m) => m.method === 'ui/notifications/host-context-changed').length >= n,
      count,
    );
    return (
      await app.evaluate(() => window.said.filter((m) => m.method === 'ui/notifications/host-context-changed'))
    ).at(-1)?.params;
  };
  const first = (await app.evaluate(() => window.init())).result as { hostContext: { locale?: string; theme: string } };
  assert.equal(first.hostContext.locale, 'de-DE', "the browser's language when the host names none");
  assert.equal(first.hostContext.theme, 'light');
  await page.evaluate(() => window.app.setLocale('en-gb'));
  assert.deepEqual(await told(1), { locale: 'en-GB' });
  await page.evaluate(() => {
    document.querySelector<HTMLElement>('#apps')!.dataset.theme = 'dark';
    window.app.themeChanged();
  });
  assert.deepEqual(await told(2), { theme: 'dark' });
  await page.evaluate(() => {
    document.querySelector<HTMLElement>('iframe[data-app-frame="b"]')!.style.width = '420px';
  });
  assert.deepEqual(await told(3), { containerDimensions: { width: 420, maxHeight: 2000 } });
  await page.evaluate(() => window.app.setStyles({ '--color-background-primary': '#ffffff' }));
  assert.deepEqual(await told(4), { styles: { variables: { '--color-background-primary': '#ffffff' } } });
  await page.close();
});

test('apps are asked to tear down before their frames go: the window waits for an answer, or for the wait to be over', async () => {
  const page = await win.open();
  await page.evaluate(() => window.app.frames());
  const answers = await frameApp(page, 'answers', '/answers.html');
  const silent = await frameApp(page, 'silent');
  await answers.evaluate(() => window.init());
  await silent.evaluate(() => window.init());
  assert.equal(await page.evaluate(() => window.app.tearDown('#apps')), true);
  for (const app of [answers, silent])
    assert.ok(await app.evaluate(() => window.said.some((m) => m.method === 'ui/resource-teardown')));
  assert.equal(await page.evaluate(() => window.app.tearDown('#surfaces')), false, 'no app there');
  // a frame that goes with what holds it is asked too, as it goes
  await page.evaluate(() => {
    const holder = document.createElement('div');
    holder.id = 'holder';
    document.querySelector('#apps')!.append(holder);
  });
  await page.evaluate((src) => {
    const frame = document.createElement('iframe');
    Object.entries({
      'data-app-frame': 'held',
      'data-app-resource': 'ui://test/held',
      sandbox: 'allow-scripts',
    }).forEach(([k, v]) => frame.setAttribute(k, v));
    frame.src = src;
    document.querySelector('#holder')!.append(frame);
  }, `${win.framesAt}/app.html`);
  const held = await win.appIn(page, 'held');
  await held.evaluate(() => window.init());
  await page.evaluate(() => {
    const holder = document.querySelector('#holder')!;
    holder.dispatchEvent(new Event('ui-frames-leaving', { bubbles: true }));
  });
  await held.waitForFunction(() => window.said.some((m) => m.method === 'ui/resource-teardown'));
  await page.evaluate(() => window.app.disconnect());
  await page.close();
});

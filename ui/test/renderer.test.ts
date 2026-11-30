// A2UI surfaces in a host's window, in Chromium, drawn by A2UI's own Lit renderer: what an agent sends, exactly as
// A2UI defines it, with a catalog of the host's own beside the basic one; what comes back is A2UI's too (the person's
// action, an error of what could not be drawn), each a client-to-server message A2UI's schema takes. All synthetic.
import { afterAll, test, vi } from 'vitest';
import assert from 'node:assert/strict';
import { Server } from 'node:net';
import { BASIC_CATALOG, surfaceOf } from '../src/catalog-id.js';
import { testWindow } from './window.js';

const HOST_CATALOG = 'urn:test:host-catalog';
const win = await testWindow({});
afterAll(() => win.close());

const form = surfaceOf(
  'form',
  BASIC_CATALOG,
  [
    { id: 'root', component: 'Column', children: ['greeting', 'go'] },
    { id: 'greeting', component: 'Text', text: { path: '/greeting' } },
    { id: 'go_label', component: 'Text', text: 'Go' },
    {
      id: 'go',
      component: 'Button',
      child: 'go_label',
      action: { event: { name: 'go', context: { who: { path: '/name' } } } },
    },
  ],
  { greeting: 'Hello, Ada', name: 'Ada' },
);

test("an agent's surface is drawn as A2UI draws it; the person's click comes back as A2UI's action, with its context resolved", async () => {
  const page = await win.open();
  await page.evaluate(() => window.app.mount(false));
  assert.deepEqual(await page.evaluate((m) => window.app.apply(m), form), []);
  await page.waitForSelector('#surfaces a2ui-surface[data-surface-id="form"]');
  await page.waitForFunction(() => document.querySelector('#surfaces')?.textContent?.includes('Hello, Ada'));
  assert.deepEqual(await page.evaluate(() => window.app.surfaceIds()), ['form']);
  await page.getByRole('button', { name: 'Go' }).click();
  await page.waitForFunction(() => window.app.said.length === 1);
  const said = await page.evaluate(() => window.app.said);
  assert.equal(said[0]?.version, 'v0.9');
  assert.deepEqual(
    { ...said[0]?.action, timestamp: typeof said[0]?.action?.timestamp },
    { name: 'go', surfaceId: 'form', sourceComponentId: 'go', timestamp: 'string', context: { who: 'Ada' } },
  );
  assert.deepEqual(await page.evaluate(() => window.app.checked()), [true]);
  // the data changes, and what is drawn follows it
  await page.evaluate(() =>
    window.app.apply([
      { version: 'v0.9', updateDataModel: { surfaceId: 'form', path: '/greeting', value: 'Hello, Grace' } },
    ]),
  );
  await page.waitForFunction(() => document.querySelector('#surfaces')?.textContent?.includes('Hello, Grace'));
  // a surface deleted is taken away
  await page.evaluate(() => window.app.apply([{ version: 'v0.9', deleteSurface: { surfaceId: 'form' } }]));
  assert.equal(await page.locator('#surfaces a2ui-surface').count(), 0);
  await page.close();
});

test("a catalog the host registers draws beside A2UI's basic one, and the window says it has both", async () => {
  const page = await win.open();
  await page.evaluate(() => window.app.mount(true));
  assert.deepEqual(await page.evaluate(() => window.app.capabilities()), {
    'v0.9': { supportedCatalogIds: [HOST_CATALOG, BASIC_CATALOG] },
  });
  const surface = surfaceOf('deal', HOST_CATALOG, [
    { id: 'root', component: 'Row', children: ['badge', 'note'] },
    { id: 'badge', component: 'Badge', label: 'Won' },
    { id: 'note', component: 'Text', text: 'Fjord Bakeri' },
  ]);
  assert.deepEqual(await page.evaluate((m) => window.app.apply(m), surface), []);
  await page.waitForSelector('#surfaces test-badge .badge');
  assert.equal(await page.locator('#surfaces .badge').textContent(), 'Won');
  await page.evaluate(() => window.app.mount(false));
  const refused = await page.evaluate((m) => window.app.apply(m), surface);
  assert.equal(refused.length > 0, true, 'without its catalog, the window says it cannot draw it');
  await page.close();
});

test("what the window cannot draw comes back as A2UI's error; a batch over the limits is refused before A2UI parses it", async () => {
  const page = await win.open();
  await page.evaluate(() => window.app.mount(true));
  const errors = await page.evaluate(() =>
    window.app.apply([
      {
        version: 'v0.9',
        updateComponents: { surfaceId: 'nothing', components: [{ id: 'root', component: 'Text', text: 'x' }] },
      },
    ]),
  );
  assert.equal(errors.length, 1);
  assert.equal(errors[0]?.version, 'v0.9');
  assert.equal(typeof errors[0]?.error?.code, 'string');
  assert.deepEqual(await page.evaluate(() => window.app.said), errors, 'each error goes to the host too');
  const tooMany = await page.evaluate(() =>
    window.app.apply(Array.from({ length: 9000 }, () => ({ version: 'v0.9', deleteSurface: { surfaceId: 'x' } }))),
  );
  assert.deepEqual(
    tooMany.map((e) => e.error?.code),
    ['TOO_LARGE'],
  );
  // taken away: every surface goes, and the surfaces take nothing more
  await page.evaluate(
    (m) => window.app.apply(m),
    surfaceOf('a', BASIC_CATALOG, [{ id: 'root', component: 'Text', text: 'A' }]),
  );
  await page.evaluate(() => window.app.destroy());
  assert.equal(await page.locator('#surfaces a2ui-surface').count(), 0);
  await assert.rejects(
    page.evaluate(() => window.app.apply([])),
    /taken away/,
  );
  await page.close();
});

test("a window whose server can't bind rejects its start with the error, and leaves the other closed", async () => {
  const refused = new Error('address in use');
  // the first server can't bind; the second binds as any does
  const listen = vi.spyOn(Server.prototype, 'listen').mockImplementationOnce(function (this: Server) {
    queueMicrotask(() => this.emit('error', refused));
    return this;
  });
  let servers: Server[] = [];
  try {
    await assert.rejects(testWindow({}), refused);
    servers = [...listen.mock.contexts] as Server[];
  } finally {
    listen.mockRestore();
  }
  assert.equal(servers.length, 2);
  assert.deepEqual(
    servers.map((s) => s.listening),
    [false, false],
  );
});

// A window that says what it draws (open's renderer) gets each built-in card as one component of its own: a kpi, a
// table, a list, a timeline, a record and a text; one that says nothing gets the basic catalog's parts, as before. The
// stream stays valid A2UI; in Chromium the cards draw what the model is told they show, a table's head sorts and its
// rows are picked as before, a narrow table is a line per row, a host's own drawing of a card draws in its place, and
// one panel draws on its own anywhere. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { Page as BrowserPage } from 'playwright';
import {
  BASIC_CATALOG,
  KIND_COMPONENTS,
  UI_CATALOG,
  startUi,
  memoryResults,
  type RendererCapabilities,
  type Shown,
  type ShellState,
  type WindowEvent,
} from '../src/index.js';
import { chromium, componentsIn, mcpClient, shellServer, sleep } from './helpers.js';
import { stockProcessor } from './stock-a2ui.js';

const NAMED: RendererCapabilities = {
  a2ui: 'v0.9',
  catalogs: [UI_CATALOG, BASIC_CATALOG],
  components: Object.values(KIND_COMPONENTS),
};
const componentsOf = (v: Shown, which: 'wide' | 'compact' = 'wide') => componentsIn(v[which]);

async function windowFor(renderer?: RendererCapabilities) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'card-components-'));
  const results = memoryResults(dir);
  const customers = results.add({
    server: 'crm',
    tool: 'list_customers',
    value: [
      { customer: 'Havgap Media', city: 'Bergen', owner: 'Kari', since: 2019, amount: 31050 },
      { customer: 'Brattli Verksted', city: 'Voss', owner: 'Ola', since: 2021, amount: 19800 },
      { customer: 'Fjord Bakeri', city: 'Odda', owner: 'Kari', since: 2023, amount: 4200 },
    ],
  }).id;
  const log = results.add({
    server: 'crm',
    tool: 'history',
    value: [
      { at: '2026-11-20', event: 'Called' },
      { at: '2026-11-21', event: 'Sent the offer' },
    ],
  }).id;
  const uiKit = await startUi({ waitMs: 300 });
  const shown: Shown[] = [];
  const st: { s?: ShellState } = {};
  const ui = uiKit.open(
    { results, dir },
    {
      onView: (v) => shown.push(v),
      onState: (s) => {
        st.s = s;
      },
      ...(renderer ? { renderer } : {}),
    },
  );
  const c = await mcpClient(ui.url);
  await c.json('show_view', {
    name: 'crm',
    title: 'Customers',
    panels: [
      { id: 'total', card: 'kpi', from: customers, value: 'sum(amount)', title: 'Owed' },
      { id: 'cust', card: 'table', from: customers, title: 'Customers' },
      { id: 'card', card: 'record', title: 'Customer', detail: { of: 'cust' } },
      { id: 'names', card: 'list', from: customers, label: 'customer', title: 'Names' },
      { id: 'log', card: 'timeline', from: log, title: 'History' },
      { id: 'note', card: 'text', text: 'Kari owes the most follow-up.', title: 'Note' },
    ],
  });
  const last = () => shown.filter((v) => v.name === 'crm').at(-1)!;
  return {
    ui,
    shown,
    st,
    last,
    close: async () => {
      await c.mcp.close();
      ui.close();
      await uiKit.close();
    },
  };
}

test("a window that says nothing gets the basic parts; one that names the cards' components gets each card as its own, valid to strict A2UI", async () => {
  const basic = await windowFor(),
    named = await windowFor(NAMED);
  try {
    const kinds = (v: Shown) =>
      componentsOf(v)
        .map((c) => c.component)
        .filter((n) => n.startsWith('V'));
    assert.deepEqual(kinds(basic.last()), [], 'the basic parts, as before');
    for (const which of ['wide', 'compact'] as const)
      assert.deepEqual(
        componentsOf(named.last(), which)
          .map((c) => c.component)
          .filter((n) => n.startsWith('V'))
          .sort(),
        ['VKpi', 'VList', 'VRecord', 'VTable', 'VText', 'VTimeline'],
        which,
      );
    const processor = stockProcessor(componentsOf(named.last()).map((c) => c.component));
    processor.processMessages(named.last().wide); // throws on anything strict A2UI refuses
  } finally {
    await basic.close();
    await named.close();
  }
  const v = await startUi();
  try {
    assert.throws(
      () => v.open({ results: memoryResults() }, { renderer: { a2ui: 'v2' } as unknown as RendererCapabilities }),
      /renderer:/,
    );
  } finally {
    await v.close();
  }
});

test("in Chromium, the cards' own components draw what is read back, a head sorts, a row is picked, a narrow table is lines", async () => {
  const w = await windowFor(NAMED);
  const server = await shellServer(import.meta.dirname),
    browser = await chromium.launch();
  try {
    const page: BrowserPage = await browser.newPage({ viewport: { width: 1300, height: 1000 } });
    await page.goto(server.url);
    await page.evaluate(() => window.app.shell('light'));
    await page.evaluate((v: Shown) => window.app.view(v), w.last());
    await page.evaluate((s: ShellState) => window.app.state({ ...s, maximized: 'crm' }), w.st.s!);
    await page.locator('ui-table .vk-row').nth(3).waitFor();
    for (const tag of ['ui-kpi', 'ui-table', 'ui-record', 'ui-list', 'ui-timeline', 'ui-text'])
      assert.equal(await page.locator(tag).count(), 1, tag);
    // what the window reads back is what the model is told each card shows
    let rendered: Extract<WindowEvent, { type: 'rendered' }>[] = [];
    for (let i = 0; i < 50 && !rendered.length; i++) {
      rendered = (await page.evaluate(() => window.app.events() as WindowEvent[])).filter(
        (e): e is Extract<WindowEvent, { type: 'rendered' }> => e.type === 'rendered',
      );
      if (!rendered.length) await sleep(50);
    }
    const got = rendered.at(-1)!.got;
    const probes = w.last().probes!.wide;
    assert.ok(probes.length > 8, `${probes.length} probes`);
    for (const g of got) assert.equal(g.text, probes[g.i].expect, `${probes[g.i].component} ${probes[g.i].path ?? ''}`);
    // a head sorts, as the model's sort does; a row is picked, and the record that follows it shows it
    await page.getByRole('columnheader', { name: 'amount' }).click();
    const sorted = (await page.evaluate(() => window.app.events() as WindowEvent[])).find((e) => e.type === 'view');
    assert.deepEqual(sorted, { type: 'view', view: 'crm', action: 'sort', panel: 'cust', field: 'amount' });
    assert.equal(w.ui.event(sorted), true);
    await page.evaluate((v: Shown) => window.app.view(v), w.last());
    await page.locator('ui-table .vk-row[data-row="1"]').click();
    const picked = (await page.evaluate(() => window.app.events() as WindowEvent[])).find((e) => e.type === 'view');
    assert.deepEqual(picked, { type: 'view', view: 'crm', action: 'select', panel: 'cust', from: 1 });
    assert.equal(w.ui.event(picked), true);
    assert.match(
      JSON.stringify(componentsOf(w.last())),
      /Customer: Brattli Verksted/,
      'the record follows the row picked (sorted: second is Brattli)',
    );
    await page.close();
    // narrow, the table is a line per row: its first field, the rest beneath
    const one = await shellServer(import.meta.dirname, 'app.html');
    try {
      const narrow: BrowserPage = await browser.newPage({ viewport: { width: 1000, height: 900 } });
      await narrow.goto(one.url);
      await narrow.evaluate(() => {
        window.app.width(420);
      });
      await narrow.evaluate((v: Shown) => window.app.mount(v), w.last());
      await narrow.locator('#view ui-table .vk-line').first().waitFor();
      assert.match(
        await narrow.locator('#view ui-table .vk-line').first().innerText(),
        /Fjord Bakeri[\s\S]*city: Odda/,
      );
      await narrow.close();
    } finally {
      one.close();
    }
  } finally {
    await browser.close();
    server.close();
    await w.close();
  }
});

test("in Chromium, a host's own drawing of the table draws in its place, and one panel draws on its own, with or without its title", async () => {
  const w = await windowFor(NAMED);
  const server = await shellServer(import.meta.dirname, 'app.html'),
    browser = await chromium.launch();
  try {
    const page: BrowserPage = await browser.newPage({ viewport: { width: 1200, height: 900 } });
    await page.goto(server.url);
    await page.evaluate((v: Shown) => window.app.mountHostTable(v), w.last());
    await page.locator('#view .host-table td').first().waitFor();
    assert.equal(await page.locator('#view ui-table').count(), 0, "the UI's own table is not drawn");
    assert.match(await page.locator('#view .host-table').innerText(), /Havgap Media/);
    for (const title of [true, false]) {
      await page.evaluate(([v, t]: readonly [Shown, boolean]) => window.app.drawPanel(v, 'cust', t), [
        w.last(),
        title,
      ] as const);
      await page.locator('#view ui-table .vk-row').nth(1).waitFor();
      const text = await page.locator('#view').innerText();
      assert.ok(!text.includes('Owed') && !text.includes('Kari owes'), 'the other panels are not drawn');
      assert.equal(text.includes('Customers'), title, `its title ${title ? 'drawn' : 'left to the host'}`);
    }
    await page.getByRole('columnheader', { name: 'city' }).click();
    const events = (await page.evaluate(() => window.app.events() as WindowEvent[])).filter((e) => e.type === 'view');
    assert.deepEqual(
      events.at(-1),
      { type: 'view', view: 'crm', action: 'sort', panel: 'cust', field: 'city' },
      'its events still name its view',
    );
    await page.close();
  } finally {
    await browser.close();
    server.close();
    await w.close();
  }
});

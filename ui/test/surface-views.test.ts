// A window that takes its views as a stream (onSurface): it keeps each view's surfaces from the updates and draws them as
// it draws each showing whole (onView), a gap in a view's updates asks for them again, and a view gone is dropped. In
// Chromium, a shell given only the stream draws what a shell given each showing draws. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { Page as BrowserPage } from 'playwright';
import { startUi, memoryResults, stateOf, type Shown, type ShellState, type ViewUpdate } from '../src/index.js';
import { surfaceViews } from '../src/renderer/surface-views.js';
import { chromium, mcpClient, shellServer } from './helpers.js';
import { byId } from './stock-a2ui.js';

const same = (a: Shown | undefined, b: Shown | undefined) => {
  assert.ok(a && b);
  for (const which of ['wide', 'compact'] as const)
    assert.deepEqual(byId(stateOf(a[which])), byId(stateOf(b[which])), which);
  assert.deepEqual([a.seq, a.probes], [b.seq, b.probes]);
};

async function session() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'surface-views-'));
  const results = memoryResults(dir);
  const invoices = results.add({
    server: 'accounts',
    tool: 'list_invoices',
    value: [
      { number: 'INV-2026-0412', customer: 'Havgap Media', amount: 31050 },
      { number: 'INV-2026-0418', customer: 'Brattli Verksted', amount: 19800 },
      { number: 'INV-2026-0431', customer: 'Fjord Bakeri', amount: 4200 },
    ],
  }).id;
  const uiKit = await startUi({ waitMs: 300 });
  const shown: Shown[] = [],
    updates: ViewUpdate[] = [],
    st: { s?: ShellState } = {};
  const ui = uiKit.open(
    { results, dir },
    {
      onView: (v) => shown.push(structuredClone(v)),
      onSurface: (u) => updates.push(structuredClone(u)),
      onState: (s) => {
        st.s = s;
      },
    },
  );
  const c = await mcpClient(ui.url);
  await c.json('show_view', {
    name: 'inv',
    title: 'Invoices',
    panels: [{ id: 't', card: 'table', from: invoices, title: 'Invoices' }],
  });
  ui.event({ type: 'view', view: 'inv', action: 'sort', panel: 't', field: 'amount', dir: 'asc' });
  await c.json('show_view', {
    name: 'inv',
    title: 'Invoices',
    panels: [
      { id: 't', card: 'table', from: invoices, title: 'Invoices' },
      { id: 'n', card: 'kpi', from: invoices, value: 'sum(amount)', title: 'Total' },
    ],
  });
  return {
    ui,
    shown,
    updates,
    st,
    close: async () => {
      await c.mcp.close();
      ui.close();
      await uiKit.close();
    },
  };
}

test('a window keeps each view from its updates as each showing has it; a gap asks for the view again; a view gone is dropped', async () => {
  const s = await session();
  try {
    const asked: string[] = [];
    const views = surfaceViews({ resync: (view) => asked.push(view) });
    const ours = s.updates.filter((u) => u.view === 'inv'),
      showings = s.shown.filter((v) => v.name === 'inv');
    assert.equal(ours.length, showings.length);
    for (const [i, u] of ours.entries()) same(views.apply(u), showings[i]);
    same(views.view('inv'), showings.at(-1));

    // a window that missed the second update keeps the first and asks again; the whole view brings it back
    const late = surfaceViews({ resync: (view) => asked.push(view) });
    late.apply(ours[0]);
    assert.equal(late.apply(ours[2]), undefined, 'nothing new to draw');
    same(late.view('inv'), showings[0]);
    assert.deepEqual(asked, ['inv']);
    same(late.apply(s.ui.surfaces()[0]), showings.at(-1));
    // one that opens with an update from the middle asks too, and draws nothing until it has the view whole
    assert.equal(surfaceViews({ resync: (view) => asked.push(view) }).apply(ours[1]), undefined);
    assert.deepEqual(asked, ['inv', 'inv']);
    assert.equal(views.apply({ view: 'inv', rev: ours.length + 1, wide: [], compact: [], gone: true }), undefined);
    assert.equal(views.view('inv'), undefined);
  } finally {
    await s.close();
  }
});

test('in Chromium, a shell given only the stream draws what a shell given each showing draws, and asks again for what it missed', async () => {
  const s = await session();
  const server = await shellServer(import.meta.dirname),
    browser = await chromium.launch();
  const drawn = async (feed: (page: BrowserPage) => Promise<void>) => {
    const page: BrowserPage = await browser.newPage({ viewport: { width: 1200, height: 900 } });
    await page.goto(server.url);
    await page.evaluate(() => window.app.shell('light'));
    await feed(page);
    await page.evaluate((st: ShellState) => window.app.state(st), s.st.s!);
    await page.locator('.ui-pane[data-view="inv"] a2ui-surface').first().waitFor();
    await page.waitForTimeout(200);
    return page;
  };
  try {
    const whole = await drawn(async (page) => {
      for (const v of s.shown) await page.evaluate((x: Shown) => window.app.view(x), v);
    });
    const streamed = await drawn(async (page) => {
      for (const u of s.updates) await page.evaluate((x: ViewUpdate) => window.app.surface(x), u);
    });
    const text = (page: BrowserPage) => page.locator('.ui-pane[data-view="inv"]').innerText();
    assert.equal(await text(streamed), await text(whole));
    assert.match(
      await text(streamed),
      /Fjord Bakeri[\s\S]*Total\s+55,050/,
      'the panel the last showing added, from its update alone',
    );
    await streamed.evaluate(() => window.app.events());
    const ours = s.updates.filter((u) => u.view === 'inv');
    await streamed.evaluate((x: ViewUpdate) => window.app.surface(x), {
      ...ours.at(-1)!,
      rev: ours.at(-1)!.rev + 2,
    });
    assert.deepEqual(await streamed.evaluate(() => window.app.events()), [{ type: 'resync', view: 'inv' }]);
    await whole.close();
    await streamed.close();
  } finally {
    await browser.close();
    server.close();
    await s.close();
  }
});

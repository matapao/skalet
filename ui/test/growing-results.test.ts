// A result that grows while its call runs: the host adds it as still arriving, appends rows or text as they come and
// says it again; each view that shows it is drawn again where it is, at most once every 80 ms, and a host that takes
// the stream is sent the rows that came, as data at their places, with no new surface. In Chromium, rows that come
// while the person has scrolled keep the pane where it was. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { Page as BrowserPage } from 'playwright';
import { startUi, memoryResults, type ShellState, type ViewUpdate } from '../src/index.js';
import { chromium, mcpClient, shellServer, sleep } from './helpers.js';

const until = async (f: () => boolean, ms = 8000) => {
  const end = Date.now() + ms;
  while (!f()) {
    if (Date.now() > end) throw new Error('timed out');
    await sleep(20);
  }
};
type Marked = HTMLElement & { __mark?: string }; // a surface the test marks, to know it again
const kinds = (messages: Record<string, unknown>[]) => messages.map((m) => Object.keys(m).find((k) => k !== 'version'));
const row = (i: number) => ({
  number: `INV-2026-${String(1000 + i)}`,
  customer: ['Havgap Media', 'Brattli Verksted', 'Fjord Bakeri'][i % 3],
  amount: 1000 + i * 10,
});

test('a result still arriving grows by rows and text, and is done; nothing else grows', () => {
  const results = memoryResults(fs.mkdtempSync(path.join(os.tmpdir(), 'growing-store-')));
  const rows = results.add({ server: 'accounts', tool: 'list_invoices', value: [row(0), row(1)], partial: true });
  assert.equal(rows.partial, true);
  results.append(rows.id, { rows: [row(2), row(3), row(4)] });
  assert.deepEqual(
    rows.rows?.map((r) => r.number),
    ['INV-2026-1000', 'INV-2026-1001', 'INV-2026-1002', 'INV-2026-1003', 'INV-2026-1004'],
  );
  const empty = results.add({ server: 'accounts', tool: 'list_invoices', value: [], partial: true });
  results.append(empty.id, { rows: [row(0)] });
  assert.deepEqual(empty.rows, [row(0)], 'rows after none');
  const text = results.add({ server: 'notes', tool: 'summarise', text: 'Two invoices', partial: true });
  results.append(text.id, { text: ' are overdue.', done: true });
  assert.deepEqual([text.text, text.partial], ['Two invoices are overdue.', undefined]);
  assert.throws(() => results.append(text.id, { text: ' More.' }), /not a result still arriving/);
  const one = results.add({ server: 'crm', tool: 'get_customer', value: { name: 'Havgap Media' }, partial: true });
  assert.throws(() => results.append(one.id, { rows: [row(0)] }), /a value of its own, not rows/);
});

test('a view of a result that grows is drawn again as it grows: the rows that came, as data; drawn at most once every 80 ms', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'growing-'));
  const results = memoryResults(dir);
  const growing = results.add({ server: 'accounts', tool: 'list_invoices', value: [row(0), row(1)], partial: true });
  const uiKit = await startUi({ waitMs: 300 });
  const updates: ViewUpdate[] = [];
  const ui = uiKit.open({ results, dir }, { onSurface: (u) => updates.push(structuredClone(u)) });
  const { mcp, json, call } = await mcpClient(ui.url);
  try {
    ui.result(growing.id);
    assert.match((await call('results', {})).text, /still arriving/, 'the model is told it is still arriving');
    await json('show_view', {
      name: 'inv',
      title: 'Invoices',
      panels: [{ id: 't', card: 'table', from: growing.id, title: 'Invoices' }],
    });
    const at = updates.length;
    results.append(growing.id, { rows: [row(2), row(3)] });
    ui.result(growing.id);
    await until(() => updates.length > at);
    const grown = updates.at(-1)!;
    assert.ok(
      !kinds(grown.wide).includes('createSurface') && !kinds(grown.wide).includes('deleteSurface'),
      'the same surface',
    );
    // a column's width follows how long its text is, so rows that come may widen it: its head and its cell, no more
    const changed = grown.wide.flatMap(
      (m) => (m.updateComponents as { components?: { id: string; weight?: number }[] } | undefined)?.components ?? [],
    );
    assert.ok(
      changed.every((c) => /^p_t__(hb|c)\d+$/.test(c.id) && c.weight !== undefined),
      JSON.stringify(changed),
    );
    const paths = grown.wide.flatMap((m) => (m.updateDataModel ? [(m.updateDataModel as { path: string }).path] : []));
    assert.ok(paths.includes('/panels/p_t/rows/2') && paths.includes('/panels/p_t/rows/3'), paths.join(' '));

    // ten parts at once are drawn once or twice, not ten times
    const before = updates.length;
    for (let i = 4; i < 14; i++) {
      results.append(growing.id, { rows: [row(i)] });
      ui.result(growing.id);
    }
    await sleep(400);
    assert.ok(updates.length - before <= 2, `${updates.length - before} updates for ten parts`);
    // done: drawn once more, then said again it draws nothing
    results.append(growing.id, { done: true });
    ui.result(growing.id);
    await sleep(300);
    const done = updates.length;
    ui.result(growing.id);
    await sleep(300);
    assert.equal(updates.length, done, 'a result done is not drawn again');
    assert.doesNotMatch((await call('results', {})).text, /still arriving/);
  } finally {
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
});

test('in Chromium, rows that come while the person has scrolled the pane keep it where it was, and the surface is the same', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'growing-window-'));
  const results = memoryResults(dir);
  const growing = results.add({
    server: 'accounts',
    tool: 'list_invoices',
    value: Array.from({ length: 40 }, (_, i) => row(i)),
    partial: true,
  });
  const uiKit = await startUi({ waitMs: 300 });
  const updates: ViewUpdate[] = [];
  const st: { s?: ShellState } = {};
  const ui = uiKit.open(
    { results, dir },
    {
      onSurface: (u) => updates.push(structuredClone(u)),
      onState: (s) => {
        st.s = s;
      },
    },
  );
  const { mcp, json } = await mcpClient(ui.url);
  const server = await shellServer(import.meta.dirname),
    browser = await chromium.launch();
  try {
    ui.result(growing.id);
    await json('show_view', {
      name: 'inv',
      title: 'Invoices',
      panels: [{ id: 't', card: 'table', from: growing.id, title: 'Invoices' }],
    });
    const page: BrowserPage = await browser.newPage({ viewport: { width: 1000, height: 500 } });
    await page.goto(server.url);
    await page.evaluate(() => window.app.shell('light'));
    let sent = 0;
    const feed = async () => {
      for (const u of updates.slice(sent)) await page.evaluate((x: ViewUpdate) => window.app.surface(x), u);
      sent = updates.length;
      await page.evaluate((s: ShellState) => window.app.state(s), st.s!);
    };
    await feed();
    const body = page.locator('.ui-pane[data-view="inv"] .ui-pane-body');
    await page.locator('.ui-pane[data-view="inv"] a2ui-surface').waitFor();
    await body.evaluate((el) => {
      el.scrollTop = 300;
      el.querySelector<Marked>('a2ui-surface')!.__mark = 'first';
    });
    for (let part = 0; part < 6; part++) {
      results.append(growing.id, { rows: Array.from({ length: 10 }, (_, i) => row(40 + part * 10 + i)) });
      ui.result(growing.id);
      await until(() => updates.length > sent);
      await feed();
    }
    await page.waitForTimeout(200);
    const after = await body.evaluate((el) => ({
      top: el.scrollTop,
      mark: el.querySelector<Marked>('a2ui-surface')!.__mark,
      text: (el as HTMLElement).innerText,
    }));
    assert.equal(after.top, 300, 'the pane stays where the person scrolled it');
    assert.equal(after.mark, 'first', 'the same surface, drawn again in place');
    assert.match(after.text, /INV-2026-1099/, 'the rows that came are drawn');
    await page.close();
  } finally {
    await browser.close();
    server.close();
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
});

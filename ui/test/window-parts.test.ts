// The window as parts a host builds it of: a shell that leaves out its bar and its panes' heads, lays out by the
// window's own breakpoints (and the session with it, so what the model is told is what is drawn), or is as tall as its
// content for a page that scrolls; and <ui-view> and <ui-panel>, which any framework puts in its page and which
// say what the person does as a ui-event. In Chromium. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { Page as BrowserPage } from 'playwright';
import { startUi, memoryResults, type Shown, type ShellState, type WindowEvent } from '../src/index.js';
import { chromium, mcpClient, shellServer, sleep } from './helpers.js';

type Marked = HTMLElement & { __mark?: string }; // a surface the test marks, to know it again
async function session() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'window-parts-'));
  const results = memoryResults(dir);
  const rows = results.add({
    server: 'crm',
    tool: 'list_customers',
    value: [
      { customer: 'Havgap Media', amount: 31050 },
      { customer: 'Brattli Verksted', amount: 19800 },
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
    },
  );
  const c = await mcpClient(ui.url);
  await c.json('show_view', {
    name: 'crm',
    title: 'Customers',
    panels: [
      { id: 'cust', card: 'table', from: rows, title: 'Customers' },
      { id: 'n', card: 'kpi', from: rows, value: 'sum(amount)', title: 'Owed' },
    ],
  });
  await c.json('show_view', {
    name: 'notes',
    title: 'Notes',
    panels: [{ id: 'x', card: 'text', text: 'Call Kari on Monday.' }],
  });
  return {
    ui,
    shown,
    st,
    last: (name: string) => shown.filter((v) => v.name === name).at(-1)!,
    close: async () => {
      await c.mcp.close();
      ui.close();
      await uiKit.close();
    },
  };
}
const events = (page: BrowserPage) => page.evaluate(() => window.app.events() as WindowEvent[]);

test("in Chromium, a shell without its bar and its panes' heads, laid out by the window's breakpoints, and one as tall as its content", async () => {
  const s = await session();
  const server = await shellServer(import.meta.dirname),
    browser = await chromium.launch();
  try {
    const page: BrowserPage = await browser.newPage({ viewport: { width: 1100, height: 800 } });
    await page.goto(server.url);
    await page.evaluate(() =>
      window.app.shellWith({ chrome: { bar: false, paneHead: false }, layout: { phone: 1200 } }),
    );
    for (const v of [s.last('crm'), s.last('notes')]) await page.evaluate((x: Shown) => window.app.view(x), v);
    await page.evaluate((st: ShellState) => window.app.state(st), s.st.s!);
    await page.locator('.ui-pane[data-view="crm"] a2ui-surface').waitFor();
    const parts = await page.evaluate(() => ({
      bar: getComputedStyle(document.querySelector('.ui-bar')!).display,
      head: getComputedStyle(document.querySelector('.ui-pane-head')!).display,
      height: getComputedStyle(document.querySelector('.ui-shell')!).getPropertyValue('--ui-bar-height').trim(),
    }));
    assert.deepEqual(parts, { bar: 'none', head: 'none', height: '0px' }, 'left out, and its room with it');
    // the window says its breakpoints with its size; the session lays out by them, and so the window does too
    let said: WindowEvent | undefined;
    for (let i = 0; i < 40 && !said; i++) {
      said = (await events(page)).find((e) => e.type === 'window');
      if (!said) await sleep(50);
    }
    assert.deepEqual(said?.type === 'window' ? said.options : undefined, { phone: 1200 });
    assert.equal(s.ui.event(said!), true);
    assert.equal(s.st.s!.options.phone, 1200, 'the session lays out by it');
    await page.evaluate((st: ShellState) => window.app.state(st), s.st.s!);
    await page.waitForFunction(() => document.querySelector('.ui-shell')?.getAttribute('data-mode') === 'stacked');
    assert.match(JSON.stringify(s.ui.shell()), /"phone":1200/);
    // as tall as its content: its panes one after another, the page scrolls, not the shell
    await page.evaluate(() => window.app.shellWith({ height: 'content' }));
    for (const v of [s.last('crm'), s.last('notes')]) await page.evaluate((x: Shown) => window.app.view(x), v);
    await page.evaluate((st: ShellState) => window.app.state(st), s.st.s!);
    await page.locator('.ui-pane[data-view="notes"] a2ui-surface').waitFor();
    const tall = await page.evaluate(() => {
      const root = document.querySelector<HTMLElement>('.ui-shell')!,
        desk = root.querySelector<HTMLElement>('.ui-desk')!;
      return {
        overflow: getComputedStyle(desk).overflowY,
        inner: desk.scrollHeight - desk.clientHeight,
        height: getComputedStyle(root).height,
      };
    });
    assert.equal(tall.overflow, 'visible');
    assert.ok(tall.inner <= 1, `nothing scrolls inside: ${tall.inner}`);
    await page.close();
  } finally {
    await browser.close();
    server.close();
    await s.close();
  }
});

test('in Chromium, <ui-view> draws a view and draws it again in place, <ui-panel> one of its panels, and each says what the person does', async () => {
  const s = await session();
  const server = await shellServer(import.meta.dirname, 'app.html'),
    browser = await chromium.launch();
  try {
    const page: BrowserPage = await browser.newPage({ viewport: { width: 1100, height: 800 } });
    await page.goto(server.url);
    await page.evaluate((v: Shown) => window.app.element('ui-view', v), s.last('crm'));
    await page.locator('ui-view a2ui-surface').waitFor();
    await page.evaluate(() => {
      document.querySelector<Marked>('ui-view a2ui-surface')!.__mark = 'first';
    });
    assert.equal(
      s.ui.event({ type: 'view', view: 'crm', action: 'sort', panel: 'cust', field: 'amount', dir: 'asc' }),
      true,
    );
    await page.evaluate((v: Shown) => window.app.element('ui-view', v), s.last('crm'));
    await page.waitForFunction(() =>
      /Brattli Verksted[\s\S]*Havgap Media/.test(document.querySelector('ui-view')!.textContent ?? ''),
    );
    assert.equal(
      await page.evaluate(() => document.querySelector<Marked>('ui-view a2ui-surface')!.__mark),
      'first',
      'drawn again in place',
    );
    await events(page);
    await page.getByRole('button', { name: /customer/ }).click();
    assert.deepEqual((await events(page)).at(-1), {
      type: 'action',
      view: 'crm',
      name: 'view_action',
      context: { action: 'sort', panel: 'cust', field: 'customer' },
    });
    await page.evaluate((v: Shown) => window.app.element('ui-panel', v, 'n'), s.last('crm'));
    await page.locator('ui-panel a2ui-surface').waitFor();
    const panel = await page.locator('ui-panel').innerText();
    assert.match(panel, /Owed[\s\S]*50,850/);
    assert.doesNotMatch(panel, /Havgap/);
    await page.close();
  } finally {
    await browser.close();
    server.close();
    await s.close();
  }
});

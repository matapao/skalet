// A host that draws views itself (mountView, drawSurface) gets what the person does in them as the window's events,
// as the shell reports them: a button's action and a block's own, which the session takes as they are; and what drew a
// surface takes it away, its events with it. In Chromium. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { Page as BrowserPage } from 'playwright';
import { startUi, memoryResults, type Shown, type WindowEvent } from '../src/index.js';
import { chromium, mcpClient, shellServer } from './helpers.js';

test("in Chromium, a view a host draws itself reports a sort and a slide as the window's events, which the session takes; its teardown stops them", async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'surface-events-'));
  const results = memoryResults(dir);
  const invoices = results.add({
    server: 'accounts',
    tool: 'list_invoices',
    value: [
      { number: 'INV-2026-0412', amount: 31050 },
      { number: 'INV-2026-0418', amount: 19800 },
    ],
  }).id;
  const deck = results.add({
    server: 'docs',
    tool: 'slides',
    value: [
      { title: 'Where we are', points: ['Two invoices are open'] },
      { title: 'Next', points: ['Send reminders'] },
    ],
  }).id;
  const uiKit = await startUi({ waitMs: 300 });
  const shown: Shown[] = [];
  const ui = uiKit.open({ results, dir }, { onView: (v) => shown.push(v) });
  const { mcp, json } = await mcpClient(ui.url);
  const server = await shellServer(import.meta.dirname, 'app.html'),
    browser = await chromium.launch();
  try {
    await json('show_view', {
      name: 'review',
      title: 'Review',
      panels: [
        { id: 't', card: 'table', from: invoices, title: 'Invoices' },
        { id: 's', card: 'slides', from: deck, title: 'Deck' },
      ],
    });
    const page: BrowserPage = await browser.newPage({ viewport: { width: 1100, height: 900 } });
    await page.goto(server.url);
    const events = () => page.evaluate(() => window.app.events() as WindowEvent[]);
    const first = shown.at(-1)!; // as first shown: the session draws it again once it takes the events
    for (const how of ['mountRouted', 'drawRouted'] as const) {
      await page.evaluate(([v, h]: readonly [Shown, 'mountRouted' | 'drawRouted']) => window.app[h](v), [
        first,
        how,
      ] as const);
      await page.locator('#view a2ui-surface').waitFor();
      await events();
      await page.getByRole('button', { name: 'amount' }).click();
      await page.getByRole('button', { name: 'Next slide' }).click();
      const got = await events();
      assert.deepEqual(
        got,
        [
          {
            type: 'action',
            view: 'review',
            name: 'view_action',
            context: { action: 'sort', panel: 't', field: 'amount' },
          },
          { type: 'view', view: 'review', action: 'slide', panel: 's', to: 1 },
        ],
        how,
      );
      for (const e of got) assert.equal(ui.event(e), true, `${how}: the session takes ${e.type}`);
      await page.evaluate(() => window.app.unmount());
      if (how === 'drawRouted')
        assert.equal(
          await page.locator('#view a2ui-surface').count(),
          0,
          "drawSurface's teardown takes the surface away",
        );
      await page.evaluate(() =>
        document.getElementById('view')!.dispatchEvent(
          new CustomEvent('ui-action', {
            bubbles: true,
            detail: { type: 'view', action: 'slide', panel: 's', to: 0 },
          }),
        ),
      );
      assert.deepEqual(await events(), [], `${how}: and its events with it`);
    }
    await page.close();
  } finally {
    await browser.close();
    server.close();
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
});

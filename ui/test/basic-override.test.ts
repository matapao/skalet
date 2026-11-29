// A host that draws a basic component its own way (its component under the basic one's name) sees it drawn on every
// view: on one of basic parts alone, whose catalog is the basic one, as on one that needs the UI's. In Chromium. All
// synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { Page as BrowserPage } from 'playwright';
import { BASIC_CATALOG, UI_CATALOG, startUi, memoryResults, type Shown } from '../src/index.js';
import { chromium, mcpClient, shellServer } from './helpers.js';

test("in Chromium, a host's own Text draws on a view of basic parts alone, and on one with the UI's", async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'basic-override-'));
  const results = memoryResults(dir);
  const sums = results.add({
    server: 'accounts',
    tool: 'totals',
    value: [
      { month: 'Oct', total: 31050 },
      { month: 'Nov', total: 19800 },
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
      name: 'plain',
      title: 'Plain',
      panels: [{ id: 'x', card: 'text', text: 'Two are overdue.' }],
    });
    await json('show_view', {
      name: 'mixed',
      title: 'Mixed',
      panels: [
        { id: 'x', card: 'text', text: 'Two are overdue.' },
        { id: 'c', card: 'bar-chart', from: sums, x: 'month', y: 'total' },
      ],
    });
    const catalogOf = (name: string) =>
      (shown.filter((v) => v.name === name).at(-1)!.wide[0].createSurface as { catalogId: string }).catalogId;
    assert.deepEqual([catalogOf('plain'), catalogOf('mixed')], [BASIC_CATALOG, UI_CATALOG]);
    const page: BrowserPage = await browser.newPage();
    await page.goto(server.url);
    for (const name of ['plain', 'mixed']) {
      await page.evaluate((v: Shown) => window.app.mountReplaced(v), shown.filter((v) => v.name === name).at(-1)!);
      await page.locator('#view host-text').first().waitFor();
      const texts = await page.locator('#view .host-text').allInnerTexts();
      assert.ok(texts.includes('Two are overdue.'), `${name}: ${texts.join(' | ')}`);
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

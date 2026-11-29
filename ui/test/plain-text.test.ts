// A tool's text is drawn as it is, never as Markdown or markup: in a table's cells, a record's values and a text panel,
// even where the page has set a Markdown renderer for its own A2UI, and with no console warning about Markdown. In
// Chromium. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { Page as BrowserPage } from 'playwright';
import { startUi, memoryResults, type Shown } from '../src/index.js';
import { chromium, mcpClient, shellServer } from './helpers.js';

const NOTE = '**Overdue** <img src=x onerror="window.hit=1"> [pay](javascript:alert(1)) & more';

test('in Chromium, text from a tool is drawn as it is in cells, values and text, whatever Markdown renderer the page has set', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'plain-text-'));
  const results = memoryResults(dir);
  const invoices = results.add({
    server: 'accounts',
    tool: 'list_invoices',
    value: [
      { number: 'INV-2026-0412', note: NOTE },
      { number: 'INV-2026-0418', note: '# Not a heading' },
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
      name: 'notes',
      title: 'Notes',
      panels: [
        { id: 't', card: 'table', from: invoices, title: 'Invoices' },
        { id: 'r', card: 'record', from: invoices, title: 'First' },
        { id: 'x', card: 'text', text: NOTE },
      ],
    });
    const page: BrowserPage = await browser.newPage();
    const warnings: string[] = [];
    page.on('console', (m) => {
      if (/markdown/i.test(m.text())) warnings.push(m.text());
    });
    await page.goto(server.url);
    await page.evaluate(() => window.app.pageMarkdown());
    await page.evaluate((v: Shown) => window.app.mount(v), shown.at(-1)!);
    await page.locator('#view a2ui-surface').waitFor();
    await page.waitForTimeout(300); // a renderer's answer comes after the text is first drawn
    const drawn = await page.evaluate(() => ({
      text: document.getElementById('view')!.innerText,
      marked: document.querySelectorAll('#view .page-markdown, #view img, #view a[href^="javascript"], #view h1')
        .length,
      hit: window.hit,
    }));
    assert.equal(drawn.marked, 0, "no markup from the text, and none from the page's renderer");
    assert.equal(drawn.hit, undefined);
    assert.equal(drawn.text.split(NOTE).length - 1, 3, 'the note as it is, in the cell, the value and the text panel');
    assert.ok(drawn.text.includes('# Not a heading'));
    assert.deepEqual(warnings, [], 'no warning about Markdown');
    await page.close();
  } finally {
    await browser.close();
    server.close();
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
});

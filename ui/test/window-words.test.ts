// What the blocks say in the window comes from the view's words, as the rest of their words do: who signed what, the
// slides' buttons, the map's and the diagram's names and the map's places of no group, and the column of
// tasks with no state; in English by default, and in Bokmål and Nynorsk. In Chromium. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { Page as BrowserPage } from 'playwright';
import { startUi, memoryResults, VIEW_WORDS_NB, VIEW_WORDS_NN, type Shown, type ViewWords } from '../src/index.js';
import { chromium, mcpClient, shellServer } from './helpers.js';

async function drawnIn(words: ViewWords | undefined, page: BrowserPage) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'window-words-'));
  const results = memoryResults(dir);
  const add = (tool: string, value: unknown) => results.add({ server: 'synthetic', tool, value }).id;
  const uiKit = await startUi({ waitMs: 300, timeZone: 'UTC', ...(words ? { viewWords: words } : {}) });
  const shown: Shown[] = [];
  const ui = uiKit.open({ results, dir }, { onView: (v) => shown.push(v) });
  const { mcp, json } = await mcpClient(ui.url);
  try {
    await json('show_view', {
      name: 'words',
      title: 'Words',
      panels: [
        {
          id: 'sig',
          card: 'signature',
          from: add('signature', { who: 'Ola Nordmann', what: 'Tilbud T-2026-117', when: '2026-11-21T10:00:00Z' }),
        },
        {
          id: 'deck',
          card: 'slides',
          from: add('slides', [
            { title: 'One', points: ['First'] },
            { title: 'Two', points: ['Second'] },
          ]),
        },
        {
          id: 'map',
          card: 'map',
          from: add('sites', [
            { name: 'Lager', lat: 60.39, lon: 5.32, kind: 'store' },
            { name: 'Kai', lat: 60.4, lon: 5.31 },
          ]),
          map: { group: 'kind' },
        },
        { id: 'flow', card: 'diagram', from: add('flow', [{ from: 'Quote', to: 'Order' }]) },
        {
          id: 'todo',
          card: 'tasks',
          from: add('tasks', [{ title: 'Bestill takstein', state: 'open' }, { title: 'Ring Kari' }]),
          layout: 'board',
        },
      ],
    });
    await page.evaluate((v: Shown) => window.app.mount(v), shown.at(-1)!);
    await page.locator('#view ui-tasks').waitFor();
    await page.waitForTimeout(200);
    return await page.evaluate(() => ({
      text: document.getElementById('view')!.innerText.replace(/[\s  ]+/g, ' '),
      labels: [...document.querySelectorAll('#view [aria-label]')]
        .map((e) => e.getAttribute('aria-label'))
        .filter((l) => /slide|lysbil|map|kart|diagram/i.test(l ?? '')),
    }));
  } finally {
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
}

test("in Chromium, the words the blocks draw are the view's: English by default, Bokmål and Nynorsk when given", async () => {
  const server = await shellServer(import.meta.dirname, 'app.html'),
    browser = await chromium.launch();
  try {
    for (const [words, said] of [
      [
        undefined,
        {
          signed: 'Ola Nordmann signed Tilbud T-2026-117',
          none: '(none)',
          noState: '(no state)',
          labels: ['Map', 'Previous slide', 'Next slide', 'Diagram'],
        },
      ],
      [
        VIEW_WORDS_NB,
        {
          signed: 'Ola Nordmann signerte Tilbud T-2026-117',
          none: '(ingen)',
          noState: '(ingen status)',
          labels: ['Kart', 'Forrige lysbilde', 'Neste lysbilde', 'Diagram'],
        },
      ],
      [
        VIEW_WORDS_NN,
        {
          signed: 'Ola Nordmann signerte Tilbud T-2026-117',
          none: '(ingen)',
          noState: '(ingen status)',
          labels: ['Kart', 'Førre lysbilete', 'Neste lysbilete', 'Diagram'],
        },
      ],
    ] as const) {
      const page: BrowserPage = await browser.newPage({ viewport: { width: 1100, height: 1400 } });
      await page.goto(server.url);
      const drawn = await drawnIn(words, page);
      for (const line of [said.signed, said.none, said.noState])
        assert.ok(drawn.text.includes(line), `${line} in: ${drawn.text}`);
      assert.deepEqual(
        [...drawn.labels].sort((a, b) => String(a).localeCompare(String(b))),
        [...said.labels].sort((a, b) => a.localeCompare(b)),
      );
      await page.close();
    }
  } finally {
    await browser.close();
    server.close();
  }
});

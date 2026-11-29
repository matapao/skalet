// A calendar that carries what the host says of its days, drawn in Chromium in Bokmål: under each day's date its note
// (a label and a few lines, in its level's colour where it has one); bands as a strip in their level's colour over
// the columns of the days they cover; the hours still lined up with the days; an agenda carrying the same; and the
// account saying what the system found. All synthetic.
import { afterAll, test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { Page as BrowserPage } from 'playwright';
import { memoryResults, startUi, VIEW_WORDS_NB, type Shown } from '../src/index.js';
import { chromium, mcpClient, shellServer } from './helpers.js';

const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'week-'));
const results = memoryResults(dir);
const events = results.add({
  server: 'calendar',
  tool: 'list_events',
  value: [
    { title: 'Befaring', start: '2030-03-04T08:00:00+01:00', end: '2030-03-04T09:00:00+01:00' },
    { title: 'Levering av takstein', start: '2030-03-05T10:00:00+01:00', end: '2030-03-05T11:30:00+01:00' },
    { title: 'Sluttkontroll', start: '2030-03-07T13:00:00+01:00', end: '2030-03-07T14:00:00+01:00' },
  ],
}).id;
// what the host says of the days, in a shape of its own: the rows sit inside its result
const days = results.add({
  server: 'site',
  tool: 'site_days',
  value: {
    site: 'Nordre 4',
    days: [
      { date: '2030-03-04', label: 'Kran på plass', notes: ['Port B', 'Fra 07:00'], level: 'warning' },
      { date: '2030-03-06', label: 'Fridag' },
    ],
  },
}).id;
const bands = results.add({
  server: 'site',
  tool: 'closures',
  value: [
    { label: 'Vegen stengt', from: '2030-03-04T07:00:00+01:00', to: '2030-03-05T18:00:00+01:00', level: 'warning' },
    { label: 'Strømbrudd', from: '2030-03-06T12:00:00+01:00', to: '2030-03-06T20:00:00+01:00', level: 'critical' },
  ],
}).id;

const uiKit = await startUi({ waitMs: 300 });
const shown: Shown[] = [];
const ui = uiKit.open(
  { results, dir },
  { onView: (v) => shown.push(v), locale: 'nb-NO', timeZone: 'Europe/Oslo', viewWords: VIEW_WORDS_NB },
);
const { mcp, json } = await mcpClient(ui.url);
const server = await shellServer(import.meta.dirname, 'app.html'),
  browser = await chromium.launch();
afterAll(async () => {
  await browser.close();
  server.close();
  await mcp.close();
  ui.close();
  await uiKit.close();
});
const last = (name: string) => shown.filter((v) => v.name === name).at(-1)!;
const PANEL = { id: 'week', card: 'events', from: events, days, bands };

async function drawn(view: Shown): Promise<BrowserPage> {
  const page: BrowserPage = await browser.newPage({ viewport: { width: 1100, height: 1000 } });
  await page.goto(server.url);
  await page.evaluate((v) => {
    window.app.width(1040);
    window.app.catalog('view', v, { theme: true });
  }, view);
  await page.locator('ui-events .vb-dayhead').first().waitFor();
  return page;
}
const plain = (s: string) => s.replace(/[  ]/g, ' ');

test("a week in Bokmål carries the host's note under each day and its bands over the days they cover", async () => {
  const account = await json('show_view', { name: 'week', title: 'Uke 10', panels: [{ ...PANEL, layout: 'week' }] });
  const page = await drawn(last('week'));
  try {
    const columns = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>('ui-events .vb-day')].map((day) => {
        const note = day.querySelector<HTMLElement>('.vb-dayhead .vb-daynote');
        return {
          label: note?.querySelector('.vb-daylabel')?.textContent ?? '',
          lines: [...(note?.querySelectorAll('.vb-daylines li') ?? [])].map((li) => li.textContent ?? ''),
          level: [...(note?.classList ?? [])].find((c) => c.startsWith('vb-level-')) ?? '',
          box: (() => {
            const b = day.getBoundingClientRect();
            return [Math.round(b.left), Math.round(b.right)];
          })(),
        };
      }),
    );
    assert.equal(columns.length, 7, "seven days in a row, from the first event's");
    assert.deepEqual(
      columns.slice(0, 3).map((d) => [d.label, d.lines, d.level]),
      [
        ['Kran på plass', ['Port B', 'Fra 07:00'], 'vb-level-warning'],
        ['', [], ''],
        ['Fridag', [], ''],
      ],
    );
    const strips = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>('ui-events .vb-bands .vb-band')].map((w) => {
        const b = w.getBoundingClientRect();
        return {
          level: [...w.classList].find((c) => c.startsWith('vb-level-')),
          text: w.textContent ?? '',
          box: [Math.round(b.left), Math.round(b.right)],
          colour: getComputedStyle(w).borderLeftColor,
        };
      }),
    );
    assert.equal(strips.length, 2);
    assert.equal(strips[0].level, 'vb-level-warning');
    assert.match(plain(strips[0].text), /^Vegen stengt · 4\. mars 2030.*07:00 – 5\. mars 2030.*18:00$/);
    assert.deepEqual(
      strips[0].box,
      [columns[0].box[0], columns[1].box[1]],
      'over the columns of the two days it covers',
    );
    assert.deepEqual([strips[1].level, strips[1].box], ['vb-level-critical', [columns[2].box[0], columns[2].box[1]]]);
    assert.notEqual(strips[0].colour, strips[1].colour);
    // the hours still line up with the days, however tall their heads are
    const lined = await page.evaluate(() => {
      const hours = document.querySelector('ui-events .vb-hours div')!.getBoundingClientRect().top;
      return [...document.querySelectorAll('ui-events .vb-daybody')].map((b) =>
        Math.round(b.getBoundingClientRect().top - hours),
      );
    });
    assert.deepEqual([...new Set(lined)], [0]);
    // its account says what the system found
    const panel = account.panels[0];
    assert.equal(panel.days, '2 days carry what the host says of them, by day in Europe/Oslo');
    assert.deepEqual(panel.bands, [
      'warning · Vegen stengt · 2030-03-04 to 2030-03-05',
      'critical · Strømbrudd · 2030-03-06 to 2030-03-06',
    ]);
  } finally {
    await page.close();
  }
});

test('an agenda carries the same: each day with events or a note, and the bands that cover it under its date', async () => {
  await json('show_view', { name: 'agenda', title: 'Uke 10', panels: [PANEL] });
  const page = await drawn(last('agenda'));
  try {
    const heads = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>('ui-events .vb-agenda > .vb-dayhead')].map((h) => ({
        label: h.querySelector('.vb-daylabel')?.textContent ?? '',
        banded: (() => {
          const out: string[] = [];
          for (let n = h.nextElementSibling; n?.classList.contains('vb-band'); n = n.nextElementSibling)
            out.push(n.className);
          return out;
        })(),
      })),
    );
    assert.deepEqual(
      heads.map((h) => h.label),
      ['Kran på plass', '', 'Fridag', ''],
    );
    assert.deepEqual(
      heads.map((h) => h.banded),
      [
        ['vb-banner vb-band vb-level-warning'],
        ['vb-banner vb-band vb-level-warning'],
        ['vb-banner vb-band vb-level-critical'],
        [],
      ],
    );
  } finally {
    await page.close();
  }
});

test('days or bands from a result that is not there are refused, with which', async () => {
  const r = (await mcp.callTool({
    name: 'show_view',
    arguments: { name: 'none', title: 'None', panels: [{ card: 'events', from: events, bands: 'r-none' }] },
  })) as { content: { text: string }[] };
  assert.match(r.content[0].text, /bands: no result "r-none"/);
});

test('show_view tells the model what a calendar carries, and nothing of any one kind of data', async () => {
  const { tools } = await mcp.listTools();
  const show = tools.find((t) => t.name === 'show_view')!;
  assert.match(JSON.stringify(show.inputSchema), /A week or an agenda carries what the host says of its days/);
  assert.doesNotMatch(`${show.description ?? ''} ${JSON.stringify(show.inputSchema)}`, /weather|forecast|temperature/i);
});

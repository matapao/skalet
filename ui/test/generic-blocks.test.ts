// The UI's core names none of its blocks: what a block says of itself (its summary line, what the model is told of it,
// how it previews a payload, whether it waits for the person or is a notice, whether it shows a person's answer) is the
// block's own, through hooks any card has, so a host's card says the same of itself. A calendar takes what each day
// carries and bands over days as data, and draws them; and a host checks a field's value its own way. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { Page as BrowserPage } from 'playwright';
import {
  BLOCKS,
  previewOf,
  readAnswer,
  startUi,
  memoryResults,
  WORDS,
  z,
  type Ask,
  type CardDef,
  type Shown,
  type ViewPresentation,
} from '../src/index.js';
import { chromium, mcpClient, shellServer } from './helpers.js';

const src = path.join(import.meta.dirname, '..', '..', 'src');
const CORE = [
  ...fs.readdirSync(src).map((f) => path.join(src, f)),
  ...fs.readdirSync(path.join(src, 'server')).map((f) => path.join(src, 'server', f)),
].filter((f) => f.endsWith('.ts') && !/[/\\](blocks?|block-[\w-]+)\.ts$/.test(f) && !f.endsWith('.d.ts'));

test('no core module names a block: each block says what is its own through the hooks any card has', () => {
  const names = BLOCKS.map((b) => b.name).join('|');
  const naming = new RegExp(`card === '(${names})'|\\.get\\('(${names})'\\)|\\['(${names})'(, '(${names})')+\\]`);
  const found = CORE.flatMap((f) =>
    fs
      .readFileSync(f, 'utf8')
      .split('\n')
      .map((line, i) => [path.relative(src, f), i + 1, line] as const),
  )
    .filter(([, , line]) => naming.test(line))
    .map(([f, n]) => `${f}:${n}`);
  assert.deepEqual(found, []);
});

test("a host's card says of itself what a block does: its line, what the model is told, its preview, that it waits", async () => {
  const progress: CardDef = {
    name: 'progress',
    about: 'one bar per row, done out of total',
    component: 'Progress',
    fields: { done: z.string().optional().describe('progress: the field with how much is done') },
    rows: (rows) => ({ rows, waits: true }),
    summary: (_p, d) => `${d.rows?.length ?? 0} jobs`,
    prompt: ' Long jobs are shown as one progress panel.',
    preview: (o) => (Array.isArray(o.jobs) ? { title: 'The jobs, exactly as they will run', pick: 'jobs' } : undefined),
  };
  assert.deepEqual(previewOf({ jobs: [{ id: 1 }] }, [progress]), {
    card: 'progress',
    title: 'The jobs, exactly as they will run',
    pick: 'jobs',
  });
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'generic-cards-'));
  const results = memoryResults(dir);
  const jobs = results.add({
    server: 'work',
    tool: 'jobs',
    value: [
      { name: 'Import', done: 3 },
      { name: 'Index', done: 1 },
    ],
  }).id;
  const uiKit = await startUi({ waitMs: 300, cards: [progress] });
  const presented = new Map<string, ViewPresentation>();
  const ui = uiKit.open({ results, dir }, { onPresentation: (v) => presented.set(v.name, v) });
  const { mcp, json } = await mcpClient(ui.url);
  try {
    const tools = await mcp.listTools();
    assert.match(
      tools.tools.find((t) => t.name === 'show_view')!.description ?? '',
      /Long jobs are shown as one progress panel\./,
    );
    await json('show_view', {
      name: 'work',
      title: 'Work',
      panels: [{ id: 'p', card: 'progress', from: jobs, done: 'done' }],
    });
    const view = presented.get('work')!;
    assert.equal(view.panels[0].summary.line, '2 jobs');
    assert.equal(view.waits, true, 'it waits for the person, as the card shaped it');
  } finally {
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
});

test('in Chromium, a calendar draws what each day carries and the bands over its days, as the host gives them', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'generic-days-'));
  const results = memoryResults(dir);
  const events = results.add({
    server: 'calendar',
    tool: 'list_events',
    value: [{ title: 'Befaring', start: '2026-11-23T09:00:00Z', end: '2026-11-23T10:00:00Z' }],
  }).id;
  const uiKit = await startUi({ waitMs: 300, timeZone: 'UTC' });
  const shown: Shown[] = [];
  const ui = uiKit.open({ results, dir }, { onView: (v) => shown.push(v) });
  const { mcp, json } = await mcpClient(ui.url);
  const server = await shellServer(import.meta.dirname, 'app.html'),
    browser = await chromium.launch();
  try {
    const account = await json('show_view', {
      name: 'week',
      title: 'Week 48',
      panels: [
        {
          id: 'cal',
          card: 'events',
          from: events,
          layout: 'week',
          days: [
            { day: '2026-11-23', label: 'Crane on site', lines: ['Gate B', 'From 07:00'], level: 'warning' },
            { day: '2026-11-25', label: 'Holiday' },
          ],
          bands: [{ from: '2026-11-24', to: '2026-11-26', level: 'critical', label: 'Road closed' }],
        },
      ],
    });
    assert.match(String(account.panels[0].days), /2 days carry what the host says of them/);
    assert.deepEqual(account.panels[0].bands, ['critical · Road closed · 2026-11-24 to 2026-11-26']);
    const page: BrowserPage = await browser.newPage({ viewport: { width: 1200, height: 900 } });
    await page.goto(server.url);
    await page.evaluate((v: Shown) => window.app.mountThemed(v, {}), shown.at(-1)!);
    await page.locator('#view ui-events .vb-daynote').first().waitFor();
    const drawn = await page.evaluate(() => ({
      notes: [...document.querySelectorAll<HTMLElement>('#view .vb-daynote')].map((n) => [
        n.innerText.replace(/\s+/g, ' ').trim(),
        n.className.includes('vb-level-warning'),
      ]),
      band: [...document.querySelectorAll('#view .vb-bands .vb-band')].map((b) => [
        b.textContent?.trim(),
        b.className.includes('vb-level-critical'),
      ]),
    }));
    assert.deepEqual(drawn.notes, [
      ['Crane on site Gate B From 07:00', true],
      ['Holiday', false],
    ]);
    assert.deepEqual(
      drawn.band,
      [['Road closed · 24 Nov 2026 – 26 Nov 2026', true]],
      "its label and its days, in its level's colour",
    );
    await page.close();
  } finally {
    await browser.close();
    server.close();
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
});

test('a host checks a field its own way, by the name the field gives; a field that names no check it has stops the start', async () => {
  const postcode = { test: (v: string) => /^\d{4}$/.test(v), says: 'a postcode: four digits' };
  const ask: Ask = {
    ticket: 't1',
    kind: 'question',
    op: 'ask',
    title: 'Where',
    fields: { code: { type: 'string', title: 'Postcode', check: 'postcode' } },
    required: ['code'],
  };
  assert.deepEqual(readAnswer(ask, { code: '50' }, undefined, WORDS, { postcode }), {
    error: 'Postcode: a postcode: four digits',
  });
  assert.deepEqual(readAnswer(ask, { code: '5003' }, undefined, WORDS, { postcode }), { values: { code: '5003' } });
  const deliver = {
    name: 'deliver',
    description: 'Deliver a parcel',
    effect: 'write' as const,
    ask: { fields: { code: { type: 'string' as const, title: 'Postcode', check: 'postcode' } } },
  };
  await assert.rejects(startUi({ operations: [deliver] }), /field code's check "postcode" is none of iban, luhn/);
  const uiKit = await startUi({ operations: [deliver], checks: { postcode } });
  await uiKit.close();
});

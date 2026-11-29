// A card whose result has no rows says so in a line where its rows would be, never as an empty card nor by refusing the
// view: a table, a list, a timeline and a record, in the view's words, and its summary says the same. A chart still
// needs rows, a filter that keeps none of them is still refused (with the values there are), and a linked panel says
// what was picked. All synthetic.
import { afterAll, test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {
  startUi,
  memoryResults,
  VIEW_WORDS_NB,
  VIEW_WORDS_NN,
  type Shown,
  type ViewPresentation,
  type PartialViewWords,
} from '../src/index.js';
import { componentsIn, mcpClient, type AccountPanel } from './helpers.js';

const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'empty-results-'));
const results = memoryResults(dir);
const none = results.add({ server: 'accounts', tool: 'list_invoices', value: [] }).id;
const customers = results.add({
  server: 'crm',
  tool: 'list_customers',
  value: [
    { customer: 'Havgap Media', city: 'Bergen' },
    { customer: 'Nordlys AS', city: 'Tromsø' },
  ],
}).id;
const invoices = results.add({
  server: 'accounts',
  tool: 'list_invoices',
  value: [{ number: 'INV-2026-0412', customer: 'Havgap Media', amount: 31050 }],
}).id;

const uiKit = await startUi({ waitMs: 300 });
afterAll(async () => {
  await uiKit.close();
});

/** A window in a view's words: what it draws, what it presents to a host's own drawing, and the model's tools. */
async function windowIn(viewWords?: PartialViewWords) {
  const shown: Shown[] = [],
    presented = new Map<string, ViewPresentation>();
  const ui = uiKit.open(
    { results, dir },
    {
      ...(viewWords ? { viewWords } : {}),
      onView: (v) => shown.push(v),
      onPresentation: (v) => presented.set(v.name, v),
    },
  );
  const c = await mcpClient(ui.url);
  const last = (name: string) => shown.filter((v) => v.name === name).at(-1)!;
  const components = (name: string, which: 'wide' | 'compact') => componentsIn(last(name)[which]);
  return {
    ...c,
    ui,
    shown,
    presented,
    last,
    components,
    close: async () => {
      await c.mcp.close();
      ui.close();
    },
  };
}
const EMPTY = [
  { id: 'inv', card: 'table', from: none, title: 'Invoices' },
  { id: 'feed', card: 'list', from: none, title: 'Paid' },
  { id: 'log', card: 'timeline', from: none, title: 'History' },
  { id: 'one', card: 'record', from: none, title: 'Invoice' },
];

test('a table, a list, a timeline and a record with no rows each say so in a line, wide and compact, and the view is shown', async () => {
  const w = await windowIn();
  try {
    const account = await w.json('show_view', { name: 'empty', title: 'Nothing yet', panels: EMPTY });
    for (const which of ['wide', 'compact'] as const) {
      const lines = w
        .components('empty', which)
        .filter((c) => c.id.endsWith('__none'))
        .map((c) => [c.id, c.text]);
      assert.deepEqual(
        lines,
        EMPTY.map((p) => [`p_${p.id}__none`, 'No results.']),
        `${which}: a line each, where the rows would be`,
      );
      assert.equal(
        w.components('empty', which).filter((c) => c.component === 'List').length,
        0,
        `${which}: no empty list drawn`,
      );
    }
    const said = Object.fromEntries((account.panels as AccountPanel[]).map((p) => [p.id, [p.rows, p.shows]]));
    for (const id of ['inv', 'feed', 'log'])
      assert.deepEqual(said[id], [0, 'no rows: a line that says there are no results'], id);
    assert.deepEqual(said.one, [undefined, 'no row: a line that says there are no results']);
    const lines = w.presented.get('empty')!.panels.map((p) => [p.id, p.summary.line, p.rows?.length]);
    assert.deepEqual(lines, [
      ['inv', 'No results.', 0],
      ['feed', 'No results.', 0],
      ['log', 'No results.', 0],
      ['one', 'No results.', undefined],
    ]);
    // a chart draws its rows as marks, and with none there is nothing to draw: the model is told to say so instead
    assert.match(
      (
        await w.call('show_view', {
          name: 'chart',
          title: 'Chart',
          panels: [{ id: 'c', card: 'bar-chart', from: none, x: 'customer', y: 'amount' }],
        })
      ).text,
      /there are no rows to show; say so in your reply or a text panel/,
    );
    // rows that are there, and a filter that keeps none of them: most often a value written otherwise than it is
    assert.match(
      (
        await w.call('show_view', {
          name: 'typo',
          title: 'Typo',
          panels: [{ id: 't', card: 'table', from: invoices, where: { customer: 'Havgap' } }],
        })
      ).text,
      /keeps none of the 1 rows; customer has Havgap Media/,
    );
  } finally {
    await w.close();
  }
});

test("the line is in the view's words: Bokmål and Nynorsk", async () => {
  for (const [words, line] of [
    [VIEW_WORDS_NB, 'Ingen resultater.'],
    [VIEW_WORDS_NN, 'Ingen resultat.'],
  ] as const) {
    const w = await windowIn(words);
    try {
      await w.json('show_view', { name: 'empty', title: 'Ingenting', panels: EMPTY.slice(0, 1) });
      assert.equal(w.components('empty', 'wide').find((c) => c.id === 'p_inv__none')?.text, line);
      assert.equal(w.presented.get('empty')!.panels[0].summary.line, line);
    } finally {
      await w.close();
    }
  }
});

test('a linked record with nothing for what is picked says what was picked, as a linked table does', async () => {
  const w = await windowIn();
  try {
    await w.json('show_view', {
      name: 'crm',
      title: 'Customers',
      panels: [
        { id: 'cust', card: 'table', from: customers, title: 'Customers' },
        { id: 'card', card: 'record', from: invoices, title: 'Last invoice', detail: { of: 'cust', by: 'customer' } },
      ],
    });
    await w.json('act_in_view', { view: 'crm', action: 'select', panel: 'cust', key: 'Nordlys AS' });
    const text = w.components('crm', 'wide').find((c) => c.id === 'p_card__text')?.text;
    assert.equal(text, 'None for Nordlys AS: no rows where customer is Nordlys AS.');
  } finally {
    await w.close();
  }
});

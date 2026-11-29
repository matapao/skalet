// The cell rule in English, and in the host's own words: a whole number in a field named year, id, number, code and the
// like is a name, not an amount, and is written as it is, never grouped; a host names the endings its own language's
// names have (startUi's vocabulary: Norwegian compounds end in them, byggeår, varenr), and the states of a task that
// say it is done. The account states the rule the model reads, in the same words. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {
  cellIn,
  cellRule,
  CELL_RULE,
  isDone,
  memoryResults,
  startUi,
  type Shown,
  type ViewPresentation,
} from '../src/index.js';
import { chromium, mcpClient, panelsIn, shellServer } from './helpers.js';

/** A Norwegian host's vocabulary: the endings of names whose numbers are names, and its word for done. */
const NB = {
  asWritten: ['år', 'nr', 'nummer', 'kode', 'kid', 'konto', 'telefon', 'versjon'],
  done: ['ferdig'],
};
const NAMES = {
  byggeår: 1978,
  _år: 2024,
  År: 1999,
  varenr: 1001,
  kundenummer: 20451,
  postnr: 5003,
  kid: 1234567,
  bankkonto: 12345678903,
  mobiltelefon: 41234567,
  versjon: 2024,
  artikkelkode: 4711,
};

test("a whole number in a field named by one of the host's endings is written as it is; an amount is grouped", () => {
  for (const [field, n] of Object.entries(NAMES)) {
    assert.equal(cellIn(n, field, 'nb-NO', NB), String(n), field);
    assert.notEqual(cellIn(n, field, 'nb-NO'), String(n), `${field}: without the host's words, grouped`);
  }
  for (const field of ['beløp', 'antall', 'sum', 'timer'])
    assert.equal(cellIn(1978, field, 'nb-NO', NB), '1 978', field);
  assert.equal(cellIn(1978.5, 'byggeår', 'nb-NO', NB), '1 978,5'); // a fraction is a number, whatever the field
  assert.equal(cellIn(1978, 'bygge_år', 'nb-NO', NB), '1978'); // å written as a and its ring
  for (const [field, n] of [
    ['year', 2026],
    ['invoice_no', 10233],
    ['zip', 5003],
  ] as const)
    assert.equal(cellIn(n, field, 'nb-NO'), String(n), field); // English, by itself
  assert.equal(cellIn(1978, 'amount', 'nb-NO'), '1 978');
  assert.doesNotMatch(CELL_RULE, /år|nummer/);
  assert.match(cellRule(NB), /or whose names end in år, nr, nummer, kode, kid, konto, telefon, versjon, as written/);
  assert.equal(cellRule(), CELL_RULE);
  assert.deepEqual(
    ['done', 'Completed', 'ferdig', 'Ferdig', 'åpen'].map((s) => [isDone(s), isDone(s, NB)]),
    [
      [true, true],
      [true, true],
      [false, true],
      [false, true],
      [false, false],
    ],
  );
});

test("in a session, the host's vocabulary writes a table's cells, says so in the account, counts its done tasks and reaches the blocks", async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'cell-rule-')),
    results = memoryResults(dir);
  results.add({
    server: 'register',
    tool: 'buildings',
    value: [{ adresse: 'Strandgaten 12', byggeår: 1978, varenr: 1001, beløp: 48250 }],
  });
  results.add({
    server: 'work',
    tool: 'tasks',
    value: [
      { title: 'Bestill stillas', status: 'ferdig' },
      { title: 'Send tilbud', status: 'åpen' },
    ],
  });
  await assert.rejects(
    startUi({ vocabulary: { asWritten: ['år', ''] } }),
    /vocabulary: asWritten must be a list of words/,
  );
  const uiKit = await startUi({
    waitMs: 300,
    locale: 'nb-NO',
    vocabulary: { asWritten: [' År ', 'NR'], done: ['Ferdig'] },
  });
  const shown: Shown[] = [];
  const presented = new Map<string, ViewPresentation>();
  const ui = uiKit.open(
    { results, dir },
    { onView: (v) => shown.push(v), onPresentation: (v) => presented.set(v.name, v) },
  );
  const c = await mcpClient(ui.url);
  try {
    const a = await c.json('show_view', { name: 'b', title: 'Bygg', panels: [{ id: 't', card: 'table', from: 'r1' }] });
    assert.equal(
      a.format.cells,
      cellRule({ asWritten: ['år', 'nr'] }),
      "the host's words, as it gave them, in lower case",
    );
    assert.deepEqual(panelsIn(shown.at(-1)!.wide).p_t.rows[0], {
      c0: 'Strandgaten 12',
      c1: '1978',
      c2: '1001',
      c3: '48 250',
    });
    await c.json('show_view', {
      name: 'todo',
      title: 'Gjøremål',
      panels: [{ id: 'k', card: 'tasks', from: 'r2', map: { state: 'status' } }],
    });
    const tasks = panelsIn(shown.at(-1)!.wide).p_k;
    assert.deepEqual(tasks.props.vocabulary, { asWritten: ['år', 'nr'], done: ['ferdig'] }, 'the block reads them too');
    assert.match(presented.get('todo')!.panels[0].summary.line, /^1 open\b/, 'ferdig is done, so one is open');
  } finally {
    await c.mcp.close();
    ui.close();
    await uiKit.close();
  }
});

test("in Chromium, a task in one of the host's done states is drawn done, and a number named by its endings as written", async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'cell-rule-drawn-')),
    results = memoryResults(dir);
  const tasks = results.add({
    server: 'work',
    tool: 'tasks',
    value: [
      { title: 'Bestill stillas', status: 'ferdig', varenr: 1001 },
      { title: 'Send tilbud', status: 'åpen', varenr: 1002 },
    ],
  }).id;
  const uiKit = await startUi({ waitMs: 300, locale: 'nb-NO', vocabulary: NB });
  const shown: Shown[] = [];
  const ui = uiKit.open({ results, dir }, { onView: (v) => shown.push(v) });
  const { mcp, json } = await mcpClient(ui.url);
  const server = await shellServer(import.meta.dirname, 'app.html'),
    browser = await chromium.launch();
  try {
    await json('show_view', {
      name: 'todo',
      title: 'Gjøremål',
      panels: [{ id: 'k', card: 'tasks', from: tasks, map: { state: 'status' } }],
    });
    const page = await browser.newPage();
    await page.goto(server.url);
    await page.evaluate((v: Shown) => window.app.mount(v), shown.at(-1)!);
    await page.locator('#view ui-tasks .vb-task').first().waitFor();
    const marks = await page.evaluate(() =>
      [...document.querySelectorAll('#view ui-tasks .vb-task')].map((t) => (t.textContent ?? '').trim().slice(0, 1)),
    );
    assert.deepEqual(marks, ['☑', '☐'], 'ferdig is done; åpen is not');
  } finally {
    await browser.close();
    server.close();
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
});

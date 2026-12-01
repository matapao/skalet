// The main window's setups (setups.ts): two to start, switched between and stepped through, added up to their bound,
// renamed, reordered and removed; the start; places across setups; a split from a single setup into a multi one;
// what the profile's file and the launcher say, taken only as it should be, for any value (fast-check); the file kept
// whole and the panes kept before setups taken as one; and the View menu built from them (view-menu.ts).
import assert from 'node:assert/strict';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { inspect } from 'node:util';
import fc from 'fast-check';
import type { MenuItemConstructorOptions } from 'electron';
import { FIRST_SAVED, loadSetups, saveSetups } from '../src/setups-file.js';
import {
  addSetup,
  applySetup,
  atStart,
  cleanName,
  currentSetup,
  dropEverywhere,
  FIRST_SETUPS,
  keepIn,
  LAST,
  MAX_SETUPS,
  moveSetup,
  NAME_CHARS,
  placeOf,
  readSetupAction,
  readSetups,
  removeSetup,
  renameSetup,
  setStart,
  showIn,
  splitIn,
  step,
  switchTo,
  type Setups,
} from '../src/setups.js';
import { NO_TILES, panes, showPage, split } from '../src/tiles.js';
import { viewMenu, type SetupsView } from '../src/view-menu.js';

const A = 'http://127.0.0.1:4110';
const B = 'http://127.0.0.1:4111';
const C = 'http://127.0.0.1:4112';
const asOrigin = (value: unknown) =>
  typeof value === 'string' && /^http:\/\/127\.0\.0\.1:\d+$/.test(value) ? value : undefined;
const ids = (setups: Setups) => setups.list.map((setup) => setup.id);
const shownOrigins = (setups: Setups) => panes(currentSetup(setups).tiles.root).map((pane) => pane.origin);

test('two setups to start, Single first and shown, Multi after; switched to and stepped through, no further', () => {
  assert.deepEqual(
    FIRST_SETUPS.list.map(({ name, kind }) => [name, kind]),
    [
      ['Single', 'single'],
      ['Multi', 'multi'],
    ],
  );
  assert.equal(currentSetup(FIRST_SETUPS).name, 'Single');
  assert.equal(currentSetup(switchTo(FIRST_SETUPS, 'w2')).name, 'Multi');
  assert.equal(switchTo(FIRST_SETUPS, 'w9'), FIRST_SETUPS, 'no such setup');
  assert.equal(currentSetup(step(FIRST_SETUPS, 1)).id, 'w2');
  assert.equal(step(FIRST_SETUPS, -1), FIRST_SETUPS, 'none before the first');
  assert.equal(step(switchTo(FIRST_SETUPS, 'w2'), 1).current, 'w2', 'none after the last');
});

test('setups are added up to their bound, named by kind and numbered, renamed, reordered and removed, never the last', () => {
  let setups = addSetup(FIRST_SETUPS, 'multi');
  assert.deepEqual([currentSetup(setups).name, currentSetup(setups).id], ['Multi 2', 'w3'], 'the new one shows');
  setups = addSetup(setups, 'single');
  assert.equal(currentSetup(setups).name, 'Single 2');
  while (setups.list.length < MAX_SETUPS) setups = addSetup(setups, 'multi');
  assert.equal(addSetup(setups, 'multi'), setups, 'none past the bound');
  setups = renameSetup(setups, 'w1', '  Writing\n\tdesk  ');
  assert.equal(setups.list[0]?.name, 'Writing desk');
  assert.equal(renameSetup(setups, 'w1', ' \u0007 '), setups, 'an empty name changes nothing');
  assert.equal(cleanName('x'.repeat(100)).length, NAME_CHARS);
  assert.equal(cleanName('👩‍💻'.repeat(10)), '👩‍💻'.repeat(6), 'cut between characters, within the units');
  setups = moveSetup(setups, 'w1', 2);
  assert.deepEqual(ids(setups).slice(0, 3), ['w2', 'w3', 'w1']);
  assert.deepEqual(ids(moveSetup(setups, 'w1', 99)).at(-1), 'w1', 'kept within the list');
  const shown = switchTo(setups, 'w3');
  assert.equal(removeSetup(shown, 'w3').current, 'w1', 'the one after shows');
  let one: Setups = { ...FIRST_SETUPS, list: FIRST_SETUPS.list.slice(0, 1) };
  assert.equal(removeSetup(one, 'w1'), one, 'never the last');
  one = setStart(FIRST_SETUPS, 'w2');
  assert.equal(removeSetup(one, 'w2').start, LAST, 'a start on it is the last one used then');
});

test('the start is the last one used, or a setup, which shows at start', () => {
  const shown = switchTo(FIRST_SETUPS, 'w2');
  assert.equal(atStart(shown).current, 'w2', 'the last one used');
  assert.equal(atStart(setStart(shown, 'w1')).current, 'w1');
  assert.equal(setStart(shown, 'w7'), shown, 'no such setup');
});

test("an app's page shows in its place, whichever setup that is in; else in the setup shown", () => {
  let setups = switchTo(FIRST_SETUPS, 'w2');
  setups = keepIn(setups, B);
  setups = keepIn(setups, C, undefined, 'right');
  assert.deepEqual(shownOrigins(setups), [B, C]);
  assert.deepEqual(placeOf(setups, C), { setup: 'w2', pane: 'p2' });
  setups = dropEverywhere(setups, C);
  assert.deepEqual(shownOrigins(setups), [B, null], 'its place stays, empty');
  setups = switchTo(setups, 'w1');
  setups = showIn(setups, A);
  assert.deepEqual([setups.current, shownOrigins(setups)], ['w1', [A]], 'no place: where it is');
  setups = showIn(setups, C);
  assert.deepEqual([setups.current, shownOrigins(setups)], ['w2', [B, C]], 'its place, in its setup');
  assert.equal(placeOf(FIRST_SETUPS, A), undefined);
  // A single setup shows the page, and keeps no place.
  const single = keepIn(FIRST_SETUPS, A, 'p1');
  assert.deepEqual(panes(currentSetup(single).tiles.root), [{ kind: 'pane', id: 'p1', origin: A }]);
});

test('a split from a single setup lands in a multi one, beside the single one’s page when it had none', () => {
  let setups = showIn(FIRST_SETUPS, A);
  setups = splitIn(setups, 'right', B);
  assert.deepEqual([setups.current, shownOrigins(setups)], ['w2', [A, B]]);
  assert.deepEqual(
    panes(setups.list[0]?.tiles.root ?? null).map((pane) => pane.origin),
    [A],
    'the single one as it was',
  );
  // Its panes there, the split goes beside the focused one.
  setups = splitIn(switchTo(setups, 'w1'), 'down', C);
  assert.deepEqual(shownOrigins(setups), [A, B, C]);
  // With no multi setup, a new one; with none to spare, nothing.
  let only: Setups = { ...FIRST_SETUPS, list: FIRST_SETUPS.list.slice(0, 1) };
  only = splitIn(showIn(only, A), 'right', B);
  assert.deepEqual([currentSetup(only).name, shownOrigins(only)], ['Multi', [A, B]]);
  let full: Setups = { ...FIRST_SETUPS, list: FIRST_SETUPS.list.slice(0, 1) };
  while (full.list.length < MAX_SETUPS) full = { ...addSetup(full, 'single'), current: 'w1' };
  assert.equal(splitIn(full, 'right', B), full);
});

test('setups from the file are read only as they should be: else none', () => {
  const two = { ...switchTo(FIRST_SETUPS, 'w2'), list: FIRST_SETUPS.list.map((setup) => ({ ...setup })) };
  assert.deepEqual(readSetups(two, asOrigin), two);
  const named = readSetups({ ...two, list: [{ ...FIRST_SETUPS.list[0], name: '\n' }] }, asOrigin);
  assert.equal(named?.list[0]?.name, 'Single', 'a name that is none: its kind');
  assert.deepEqual(readSetups({ ...two, current: 'w9', start: 'w9', bar: 'left' }, asOrigin), {
    ...two,
    current: 'w1',
    start: LAST,
    bar: 'top',
  });
  const twoPanes = split(showPage(NO_TILES, A), 'right', B);
  for (const value of [
    null,
    { list: [] },
    {
      list: Array.from({ length: MAX_SETUPS + 1 }, (_, n) => ({
        id: `w${String(n + 1)}`,
        name: 'x',
        kind: 'multi',
        tiles: NO_TILES,
      })),
    },
    { list: [FIRST_SETUPS.list[0], FIRST_SETUPS.list[0]] },
    { list: [{ id: 'x1', name: 'a', kind: 'multi', tiles: NO_TILES }] },
    { list: [{ id: 'w1', name: 'a', kind: 'grid', tiles: NO_TILES }] },
    { list: [{ id: 'w1', name: 'a', kind: 'single', tiles: twoPanes }] },
    { list: [{ id: 'w1', name: 'a', kind: 'multi', tiles: { root: { kind: 'pane' } } }] },
  ])
    assert.equal(readSetups(value, asOrigin), undefined, inspect(value, { depth: 4 }));
});

test('what the launcher asks of the setups is read only as it should be, and applied', () => {
  const good: [unknown, unknown][] = [
    [
      { do: 'show', setup: 'w2' },
      { do: 'show', setup: 'w2' },
    ],
    [
      { do: 'step', by: -1 },
      { do: 'step', by: -1 },
    ],
    [
      { do: 'add', kind: 'single' },
      { do: 'add', kind: 'single' },
    ],
    [
      { do: 'rename', setup: 'w1', name: ' Mail ' },
      { do: 'rename', setup: 'w1', name: 'Mail' },
    ],
    [
      { do: 'move', setup: 'w1', to: 1 },
      { do: 'move', setup: 'w1', to: 1 },
    ],
    [
      { do: 'remove', setup: 'w2' },
      { do: 'remove', setup: 'w2' },
    ],
    [
      { do: 'start', start: LAST },
      { do: 'start', start: LAST },
    ],
    [
      { do: 'bar', at: 'bottom' },
      { do: 'bar', at: 'bottom' },
    ],
  ];
  for (const [value, read] of good) assert.deepEqual(readSetupAction(value), read, inspect(value));
  for (const value of [
    { do: 'show', setup: 'x' },
    { do: 'step', by: 2 },
    { do: 'add', kind: 'grid' },
    { do: 'rename', setup: 'w1', name: ' ' },
    { do: 'rename', setup: 'w1', name: 'x'.repeat(500) },
    { do: 'move', setup: 'w1', to: 1.5 },
    { do: 'move', setup: 'w1', to: -1 },
    { do: 'start', start: 'first' },
    { do: 'bar', at: 'left' },
    { do: 'nothing' },
    'show',
  ])
    assert.equal(readSetupAction(value), undefined, inspect(value));
  assert.equal(currentSetup(applySetup(FIRST_SETUPS, { do: 'step', by: 1 })).id, 'w2');
  assert.equal(applySetup(FIRST_SETUPS, { do: 'bar', at: 'bottom' }).bar, 'bottom');
  assert.equal(applySetup(FIRST_SETUPS, { do: 'start', start: 'w2' }).start, 'w2');
});

test('for any value, the setups read are within their bounds, and a value taken reads back the same', () => {
  const action = fc.record(
    {
      do: fc.constantFrom('show', 'add', 'step', 'remove', 'rename', 'move'),
      setup: fc.string(),
      by: fc.integer(),
      kind: fc.string(),
      name: fc.string(),
      to: fc.integer(),
    },
    { requiredKeys: [] },
  );
  fc.assert(
    fc.property(fc.array(action, { maxLength: 40 }), (actions) => {
      let setups = FIRST_SETUPS;
      for (const each of actions) {
        const read = readSetupAction(each);
        if (read) setups = applySetup(setups, read);
      }
      assert.ok(setups.list.length >= 1 && setups.list.length <= MAX_SETUPS);
      assert.ok(setups.list.some((setup) => setup.id === setups.current));
      assert.equal(new Set(ids(setups)).size, setups.list.length);
      assert.deepEqual(readSetups(JSON.parse(JSON.stringify(setups)), asOrigin), setups);
    }),
  );
});

test('the setups are kept whole and read back; the panes kept before setups become one of them', (t) => {
  const folder = mkdtempSync(path.join(tmpdir(), 'skalet-setups-'));
  t.after(() => rmSync(folder, { recursive: true, force: true }));
  const file = path.join(folder, 'skalet-setups.json');
  const before = path.join(folder, 'skalet-tiles.json');
  assert.deepEqual(loadSetups(file, before, asOrigin), FIRST_SAVED, 'nothing kept');
  // Panes kept before setups: split, the multi setup, shown; one pane, the single one.
  const twoPanes = split(showPage(NO_TILES, A), 'right', B);
  writeFileSync(before, JSON.stringify({ version: 1, tiles: twoPanes, visible: true }));
  const moved = loadSetups(file, before, asOrigin);
  assert.deepEqual([moved.setups.current, shownOrigins(moved.setups), moved.visible], ['w2', [A, B], true]);
  writeFileSync(before, JSON.stringify({ version: 1, tiles: showPage(NO_TILES, C), visible: false }));
  assert.deepEqual(shownOrigins(loadSetups(file, before, asOrigin).setups), [C]);
  // Kept and read back; what isn't one is none, and the setups file wins over the panes kept before.
  saveSetups(file, moved);
  assert.deepEqual(loadSetups(file, before, asOrigin), moved);
  for (const text of ['{', 'null', '{"version":2}', ' '.repeat(300_000)]) {
    writeFileSync(file, text);
    rmSync(before, { force: true });
    assert.deepEqual(loadSetups(file, before, asOrigin), FIRST_SAVED, text.slice(0, 20));
  }
});

/** A menu's items, flat: each with its submenu's after it. */
function items(menu: MenuItemConstructorOptions): MenuItemConstructorOptions[] {
  const sub = Array.isArray(menu.submenu) ? menu.submenu : [];
  return sub.flatMap((item) => [item, ...items(item)]);
}

test('the View menu names the setups, each by Cmd/Ctrl and its number, the one shown checked; and the start and bar', () => {
  const asked: unknown[] = [];
  const view: SetupsView = {
    list: [
      { id: 'w1', name: 'Single', kind: 'single' },
      { id: 'w2', name: 'Writing', kind: 'multi' },
    ],
    current: 'w2',
    start: LAST,
    bar: 'bottom',
  };
  const pages = {
    tiles: (action: unknown) => asked.push(['tiles', action]),
    setup: (action: unknown) => asked.push(['setup', action]),
    setups: () => view,
    sidebar: () => asked.push('sidebar'),
    editSetups: () => asked.push('edit'),
  };
  const all = items(viewMenu(() => pages));
  const byId = (id: string) => all.find((item) => item.id === id);
  assert.deepEqual(
    ['setup-1', 'setup-2'].map((id) => [byId(id)?.label, byId(id)?.accelerator, byId(id)?.checked]),
    [
      ['Single', 'CmdOrCtrl+1', false],
      ['Writing', 'CmdOrCtrl+2', true],
    ],
  );
  assert.equal(byId('setup-next')?.accelerator, 'CmdOrCtrl+Shift+]');
  assert.equal(byId('setup-previous')?.accelerator, 'CmdOrCtrl+Shift+[');
  assert.equal(byId('start-last')?.checked, true);
  assert.equal(byId('bar-bottom')?.checked, true);
  assert.equal(byId('bar-top')?.checked, false);
  // Every accelerator once: none clashes with another, the panes' among them.
  const keys = all.map((item) => item.accelerator).filter((key) => key !== undefined);
  assert.equal(new Set(keys).size, keys.length, inspect(keys));
  const click = (id: string) => (byId(id)?.click as (() => void) | undefined)?.();
  for (const id of ['setup-1', 'setup-next', 'setup-new-multi', 'start-w2', 'bar-top', 'setups-edit', 'close-pane'])
    click(id);
  assert.deepEqual(asked, [
    ['setup', { do: 'show', setup: 'w1' }],
    ['setup', { do: 'step', by: 1 }],
    ['setup', { do: 'add', kind: 'multi' }],
    ['setup', { do: 'start', start: 'w2' }],
    ['setup', { do: 'bar', at: 'top' }],
    'edit',
    ['tiles', { do: 'close' }],
  ]);
  // With no pages yet (the window not open), the setups' items are none, the rest as ever.
  const bare = items(viewMenu(() => undefined));
  assert.equal(bare.filter((item) => item.id?.startsWith('setup-') && /\d$/.test(item.id)).length, 0);
  assert.ok(bare.some((item) => item.id === 'split-right'));
});

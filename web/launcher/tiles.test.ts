// The panes as the launcher draws what lies between and under them (tiles.ts): what the shell says, taken only as it
// should be, for any value (fast-check); where a dragged page lands on a pane, and what the shell is asked then; the
// ratio a separator is dragged to; and the pane whose edge shows the focus.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { inspect } from 'node:util';
import fc from 'fast-check';
import {
  dropAction,
  dropAppAction,
  focusedPane,
  NO_TILES,
  ratioAt,
  readTiles,
  zoneAt,
  zoneBox,
  type SeparatorView,
  type TilesView,
} from './tiles.ts';

const A = 'http://127.0.0.1:4110';
const B = 'http://127.0.0.1:4111';
const told: TilesView = {
  visible: true,
  lifted: false,
  focus: 'p2',
  room: { x: 0, y: 56, width: 1280, height: 804 },
  panes: [
    { id: 'p1', origin: A, place: null, rect: { x: 0, y: 56, width: 638, height: 804 } },
    { id: 'p2', origin: B, place: null, rect: { x: 643, y: 56, width: 637, height: 804 } },
  ],
  separators: [
    {
      id: 's1',
      dir: 'row',
      gap: { x: 638, y: 56, width: 5, height: 804 },
      box: { x: 0, y: 56, width: 1280, height: 804 },
    },
  ],
};

test('the panes the shell tells are taken as they are', () => {
  assert.deepEqual(readTiles(told), told);
  assert.deepEqual(readTiles({ ...told, focus: 'p9' }).focus, null, 'a focus on no pane');
  assert.deepEqual(readTiles({ ...told, panes: [told.panes[0]], separators: [] }).panes.length, 1);
  const empty = { ...told, panes: [{ id: 'p1', origin: null, rect: told.room }], separators: [], focus: 'p1' };
  assert.deepEqual(readTiles(empty).panes[0]?.origin, null, 'a pane with no page yet');
});

test("a pane's place is taken as an app's by its origin, or a connector view's by its names; else it has none", () => {
  const kept = (place: unknown) =>
    readTiles({ ...told, panes: [{ ...told.panes[0], origin: null, place }, told.panes[1]] }).panes[0]?.place;
  assert.deepEqual(kept({ kind: 'app', origin: A }), { kind: 'app', origin: A });
  assert.deepEqual(kept({ kind: 'view', connector: 'mail', view: 'inbox' }), {
    kind: 'view',
    connector: 'mail',
    view: 'inbox',
  });
  for (const place of [
    { kind: 'app', origin: A + '/x' },
    { kind: 'app' },
    { kind: 'view', connector: '', view: 'inbox' },
    { kind: 'view', connector: 'mail', view: 'x'.repeat(65) },
    'app',
    null,
  ])
    assert.equal(kept(place), null, inspect(place));
});

test('what is not the panes is none: a part out of shape, or separators that are not one fewer than the panes', () => {
  const refused = [
    null,
    'tiles',
    { ...told, room: null },
    { ...told, room: { x: 0, y: 0, width: -1, height: 1 } },
    { ...told, panes: 'p1' },
    { ...told, panes: [{ id: 'p1', origin: 4, rect: told.room }, told.panes[1]] },
    { ...told, panes: [{ id: 'p1', origin: A }, told.panes[1]] },
    { ...told, separators: [{ ...told.separators[0], dir: 'diagonal' }] },
    { ...told, separators: [] },
    { ...told, panes: [told.panes[0]] },
    { ...told, panes: Array.from({ length: 17 }, (_, n) => ({ id: 'p' + n, origin: null, rect: told.room })) },
  ];
  for (const value of refused) assert.deepEqual(readTiles(value), NO_TILES, inspect(value, { depth: 3 }));
});

test('for any value, the panes are read as some, or none, and never throw', () => {
  fc.assert(
    fc.property(fc.anything(), (value) => {
      const tiles = readTiles(value);
      assert.equal(tiles.separators.length, Math.max(0, tiles.panes.length - 1));
    }),
  );
});

test('a page dragged near an edge of a pane lands beside it on that side, and in the middle, in it', () => {
  const rect = { x: 100, y: 100, width: 400, height: 200 };
  assert.equal(zoneAt(rect, 110, 200), 'left');
  assert.equal(zoneAt(rect, 490, 200), 'right');
  assert.equal(zoneAt(rect, 300, 110), 'up');
  assert.equal(zoneAt(rect, 300, 290), 'down');
  assert.equal(zoneAt(rect, 300, 200), 'middle');
  assert.equal(zoneAt({ x: 0, y: 0, width: 0, height: 0 }, 0, 0), 'middle', 'a pane with no room');
  assert.deepEqual(zoneBox(rect, 'left'), { x: 100, y: 100, width: 200, height: 200 });
  assert.deepEqual(zoneBox(rect, 'right'), { x: 300, y: 100, width: 200, height: 200 });
  assert.deepEqual(zoneBox(rect, 'up'), { x: 100, y: 100, width: 400, height: 100 });
  assert.deepEqual(zoneBox(rect, 'down'), { x: 100, y: 200, width: 400, height: 100 });
  assert.deepEqual(zoneBox(rect, 'middle'), rect);
});

test('a page landing beside a pane splits it there; in it, shows there; with no panes, is the one', () => {
  const [pane] = told.panes;
  assert.deepEqual(dropAction(pane, 'right', B), { do: 'split', side: 'right', origin: B, pane: 'p1' });
  assert.deepEqual(dropAction(pane, 'up', B), { do: 'split', side: 'up', origin: B, pane: 'p1' });
  assert.deepEqual(dropAction(pane, 'middle', B), { do: 'place', pane: 'p1', url: B + '/' });
  assert.deepEqual(dropAction(undefined, 'middle', B), { do: 'split', side: 'right', origin: B });
});

test("an app's tile landing on a pane keeps the pane, or one beside it, as the app's place; with no panes, the one", () => {
  const url = A + '/';
  const pane = told.panes[1];
  assert.deepEqual(dropAppAction(undefined, 'middle', url), { do: 'keep', url });
  assert.deepEqual(dropAppAction(pane, 'middle', url), { do: 'keep', url, pane: 'p2' });
  assert.deepEqual(dropAppAction(pane, 'left', url), { do: 'keep', url, pane: 'p2', side: 'left' });
});

test("a separator dragged gives its split the first part's share of the room beside the gap, kept off the ends", () => {
  const [line] = told.separators as [SeparatorView];
  assert.equal(ratioAt(line, 2.5 + 1275 / 2, 300), 0.5);
  assert.equal(ratioAt(line, 2.5 + 1275 / 4, 300), 0.25);
  assert.equal(ratioAt(line, -50, 300), 0.01);
  assert.equal(ratioAt(line, 5000, 300), 0.99);
  const column: SeparatorView = {
    id: 's2',
    dir: 'column',
    gap: { x: 0, y: 456, width: 800, height: 5 },
    box: { x: 0, y: 56, width: 800, height: 805 },
  };
  assert.equal(ratioAt(column, 10, 56 + 2.5 + 400), 0.5);
  assert.equal(ratioAt({ ...column, box: { ...column.box, height: 5 } }, 0, 0), 0.5, 'no room: the middle');
});

test('the focused pane shows its edge only when there are panes to tell apart', () => {
  assert.equal(focusedPane(told)?.id, 'p2');
  assert.equal(focusedPane({ ...told, panes: told.panes.slice(1), separators: [] }), undefined);
  assert.equal(focusedPane({ ...told, focus: null }), undefined);
});

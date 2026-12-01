// The main window's panes (tiles.ts): split right and down in any arrangement, closed, moved and resized; laid out to
// fill the room exactly with a thin gap between panes and none overlapping, for any tree (fast-check); walked between
// by side; and what comes from the profile's file or the launcher, taken only as it should be.
import assert from 'node:assert/strict';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { inspect } from 'node:util';
import fc from 'fast-check';
import { loadTiles, NOTHING_SAVED } from '../src/tiles-file.js';
import {
  arrange,
  closePane,
  dropPage,
  even,
  focused,
  focusPane,
  GAP,
  keep,
  MAX_DEPTH,
  MAX_PANES,
  MIN_PANE,
  neighbour,
  NO_TILES,
  paneFor,
  panes,
  place,
  readAction,
  readPlace,
  readTiles,
  resize,
  showPage,
  split,
  tabMenu,
  unkeep,
  type Rect,
  type Side,
  type Tile,
  type Tiles,
} from '../src/tiles.js';

const A = 'http://127.0.0.1:4110';
const B = 'http://127.0.0.1:4111';
const C = 'http://127.0.0.1:4112';
const ROOM: Rect = { x: 0, y: 56, width: 1280, height: 804 };
/** A page's origin as the shell takes one: a loopback address with a port, as routes.ts' pageOrigin has it. */
const asOrigin = (value: unknown) =>
  typeof value === 'string' && /^http:\/\/127\.0\.0\.1:\d+$/.test(value) ? value : undefined;
const asUrl = (value: unknown) =>
  typeof value === 'string' && value.startsWith('http://127.0.0.1:') ? value : undefined;
const origins = (tiles: Tiles) => panes(tiles.root).map((pane) => pane.origin);
/** Each pane's id with how deep it is. */
const depths = (tile: Tile | null, depth = 0): [string, number][] => {
  if (!tile) return [];
  if (tile.kind === 'pane') return [[tile.id, depth]];
  return [...depths(tile.first, depth + 1), ...depths(tile.second, depth + 1)];
};
/** The panes split until there are MAX_PANES, the shallowest each time, so they never nest past MAX_DEPTH. */
function most(): Tiles {
  let tiles = showPage(NO_TILES, A);
  for (let n = 1; n < MAX_PANES; n++) {
    const shallowest = depths(tiles.root).sort((a, b) => a[1] - b[1])[0]?.[0];
    tiles = split(tiles, n % 2 ? 'right' : 'down', null, shallowest);
  }
  return tiles;
}

test('a page shows in the focused pane, or the pane that shows it already, or as the one pane', () => {
  let tiles = showPage(NO_TILES, A);
  assert.deepEqual(tiles, { root: { kind: 'pane', id: 'p1', origin: A }, focus: 'p1' });
  tiles = showPage(tiles, B);
  assert.deepEqual(origins(tiles), [B], 'the focused pane shows it instead');
  tiles = split(tiles, 'right', A);
  assert.deepEqual(origins(tiles), [B, A]);
  assert.equal(focused(tiles)?.origin, A, 'the new pane has the focus');
  tiles = showPage(tiles, B);
  assert.equal(focused(tiles)?.origin, B, 'the pane showing it gets the focus');
  assert.deepEqual(origins(tiles), [B, A], 'and nothing moves');
});

test('a split puts the new pane on its side; a page shown elsewhere moves there; its own pane is left empty', () => {
  const one = showPage(NO_TILES, A);
  for (const [side, dir, order] of [
    ['right', 'row', [A, B]],
    ['left', 'row', [B, A]],
    ['down', 'column', [A, B]],
    ['up', 'column', [B, A]],
  ] as const) {
    const tiles = split(one, side, B);
    assert.equal(tiles.root?.kind === 'split' && tiles.root.dir, dir, side);
    assert.deepEqual(origins(tiles), order, side);
  }
  // B shown in a pane of its own moves beside A; the pane it left closes.
  const three = split(split(one, 'right', B), 'down', C);
  const moved = split(focusPane(three, 'p1'), 'up', B);
  assert.deepEqual(origins(moved), [B, A, C]);
  assert.equal(panes(moved.root).length, 3, 'no pane is left behind');
  // A page split from its own pane: it goes to the new pane, and its own pane shows nothing yet.
  const own = split(one, 'right', A);
  assert.deepEqual(origins(own), [null, A]);
  // An empty pane, as the View menu's split makes one.
  assert.deepEqual(origins(split(one, 'down', null)), [A, null]);
  assert.equal(split(NO_TILES, 'right', null), NO_TILES, 'nothing to split');
  assert.deepEqual(origins(split(NO_TILES, 'right', A)), [A], 'with no panes, the page is the one pane');
});

test('splits stop at the most panes and the deepest nesting, and change nothing then', () => {
  const tiles = most();
  assert.equal(panes(tiles.root).length, MAX_PANES);
  assert.equal(split(tiles, 'right', null), tiles, 'no more panes');
  let deep = showPage(NO_TILES, A);
  for (let n = 0; n < MAX_DEPTH; n++) deep = split(deep, 'right', null);
  assert.equal(split(deep, 'down', null), deep, 'no deeper');
});

test('a pane closed gives its room to its sibling, and the focus too when it had it; the last leaves none', () => {
  const tiles = split(split(showPage(NO_TILES, A), 'right', B), 'down', C);
  const closed = closePane(tiles);
  assert.deepEqual(origins(closed), [A, B]);
  assert.equal(focused(closed)?.origin, B, 'the sibling has the focus');
  const kept = closePane(focusPane(tiles, 'p1'), 'p3');
  assert.equal(focused(kept)?.origin, A, 'the focus stays where it was');
  assert.deepEqual(closePane(showPage(NO_TILES, A)), NO_TILES);
  assert.equal(closePane(tiles, 'p9'), tiles, 'no such pane');
  assert.deepEqual(origins(dropPage(tiles, B)), [A, C], "a page closed takes its pane's");
  assert.equal(dropPage(tiles, 'http://127.0.0.1:9'), tiles);
});

test('a page placed in a pane swaps with the pane that showed it; resizes keep off both ends; even halves', () => {
  const tiles = split(showPage(NO_TILES, A), 'right', B);
  const swapped = place(tiles, 'p1', B);
  assert.deepEqual(origins(swapped), [B, A]);
  assert.equal(focused(swapped)?.id, 'p1');
  assert.deepEqual(origins(place(tiles, 'p2', C)), [A, C], 'a page shown nowhere takes the pane');
  assert.deepEqual(origins(place(NO_TILES, 'p1', C)), [C]);
  const ratio = (t: Tiles) => (t.root?.kind === 'split' ? t.root.ratio : undefined);
  assert.equal(ratio(resize(tiles, 's1', 0.3)), 0.3);
  assert.equal(ratio(resize(tiles, 's1', 0)), 0.01);
  assert.equal(ratio(resize(tiles, 's1', 7)), 0.99);
  assert.equal(ratio(even(resize(tiles, 's1', 0.8), 's1')), 0.5);
  assert.equal(resize(tiles, 's9', 0.3), tiles, 'no such split');
});

test('the panes fill the room exactly, a gap of GAP between them, and keep MIN_PANE while the room allows it', () => {
  const tiles = split(split(showPage(NO_TILES, A), 'right', B), 'down', C);
  const placed = arrange(tiles.root, ROOM);
  assert.deepEqual(placed.panes, [
    { id: 'p1', origin: A, rect: { x: 0, y: 56, width: 638, height: 804 } },
    { id: 'p2', origin: B, rect: { x: 643, y: 56, width: 637, height: 400 } },
    { id: 'p3', origin: C, rect: { x: 643, y: 461, width: 637, height: 399 } },
  ]);
  assert.deepEqual(
    placed.separators.map(({ id, dir, gap }) => ({ id, dir, gap })),
    [
      { id: 's1', dir: 'row', gap: { x: 638, y: 56, width: GAP, height: 804 } },
      { id: 's2', dir: 'column', gap: { x: 643, y: 456, width: 637, height: GAP } },
    ],
  );
  const squeezed = arrange(resize(tiles, 's1', 0.01).root, ROOM);
  assert.equal(squeezed.panes[0]?.rect.width, MIN_PANE, 'never narrower than MIN_PANE while there is room');
  const tiny = arrange(tiles.root, { x: 0, y: 0, width: 3, height: 3 });
  assert.ok(
    tiny.panes.every(({ rect }) => rect.width >= 0 && rect.height >= 0),
    'a tiny room leaves no pane below 0',
  );
  assert.deepEqual(arrange(null, ROOM), { panes: [], separators: [] });
});

test('the focus walks to the pane beside, by side, and nowhere past the edge', () => {
  const tiles = split(split(showPage(NO_TILES, A), 'right', B), 'down', C);
  const placed = arrange(tiles.root, ROOM);
  assert.equal(neighbour(placed, 'p1', 'right'), 'p2', 'the nearest across it most: the upper of two');
  assert.equal(neighbour(placed, 'p3', 'left'), 'p1');
  assert.equal(neighbour(placed, 'p2', 'down'), 'p3');
  assert.equal(neighbour(placed, 'p3', 'up'), 'p2');
  assert.equal(neighbour(placed, 'p1', 'left'), undefined);
  assert.equal(neighbour(placed, 'p2', 'right'), undefined);
  assert.equal(neighbour(placed, null, 'left'), 'p1', 'with no focus, the first pane');
});

test("a tab's menu splits its page right or down, and closes its pane only when it has one", () => {
  const tiles = split(showPage(NO_TILES, A), 'right', B);
  assert.deepEqual(
    tabMenu(tiles, B, false).map(({ label, enabled, action }) => [label, enabled, action]),
    [
      ['Split Right', true, { do: 'split', side: 'right', origin: B }],
      ['Split Down', true, { do: 'split', side: 'down', origin: B }],
      ['Close Pane', true, { do: 'close', pane: 'p2' }],
    ],
  );
  assert.equal(tabMenu(tiles, C, false)[2]?.enabled, false, 'a page in no pane has none to close');
});

test('a tree is read only as it should be: ids of their kind once, ratios inside, pages once, within the bounds', () => {
  const tiles = split(split(showPage(NO_TILES, A), 'right', B), 'down', C);
  assert.deepEqual(readTiles(JSON.parse(JSON.stringify(tiles)), asOrigin), tiles);
  assert.deepEqual(readTiles({ root: null, focus: null }, asOrigin), NO_TILES);
  assert.equal(readTiles({ root: tiles.root, focus: 'p9' }, asOrigin)?.focus, 'p1', 'an unknown focus: the first');
  const pane = (id: string, origin: string | null): Tile => ({ kind: 'pane', id, origin });
  const pair = (first: unknown, second: unknown, more: object = {}) => ({
    kind: 'split',
    id: 's1',
    dir: 'row',
    ratio: 0.5,
    first,
    second,
    ...more,
  });
  const refused = [
    undefined,
    'tiles',
    { root: pane('s1', A) },
    { root: pane('p0', A) },
    { root: pane('p1', 'https://example.com') },
    { root: pair(pane('p1', A), pane('p1', B)) },
    { root: pair(pane('p1', A), pane('p2', A)) },
    { root: pair(pane('p1', A), pane('p2', B), { ratio: 0 }) },
    { root: pair(pane('p1', A), pane('p2', B), { ratio: Number.NaN }) },
    { root: pair(pane('p1', A), pane('p2', B), { dir: 'diagonal' }) },
    { root: pair(pane('p1', A), pane('p2', B), { id: 'p3' }) },
    { root: pair(pane('p1', A), { kind: 'pane' }) },
  ];
  for (const value of refused) assert.equal(readTiles(value, asOrigin), undefined, inspect(value, { depth: 4 }));
  // Too deep, and too many panes.
  let deep: Tile = pane('p1', null);
  for (let n = 1; n <= MAX_DEPTH + 1; n++)
    deep = { kind: 'split', id: 's' + n, dir: 'row', ratio: 0.5, first: deep, second: pane('p' + (n + 1), null) };
  assert.equal(readTiles({ root: deep }, asOrigin), undefined);
  const wide = most();
  const tooMany = {
    root: { kind: 'split', id: 's99', dir: 'row', ratio: 0.5, first: wide.root, second: pane('p99', null) },
  };
  assert.equal(readTiles(tooMany, asOrigin), undefined);
});

test("what the launcher asks is read only as it should be, else it's nothing", () => {
  const read = (value: unknown) => readAction(value, asOrigin, asUrl);
  assert.deepEqual(read({ do: 'split', side: 'right', origin: A }), { do: 'split', side: 'right', origin: A });
  assert.deepEqual(read({ do: 'split', side: 'up', origin: null, pane: 'p2' }), {
    do: 'split',
    side: 'up',
    origin: null,
    pane: 'p2',
  });
  assert.deepEqual(read({ do: 'place', pane: 'p1', url: A + '/' }), { do: 'place', pane: 'p1', url: A + '/' });
  assert.deepEqual(read({ do: 'close' }), { do: 'close' });
  assert.deepEqual(read({ do: 'close', pane: 'p2' }), { do: 'close', pane: 'p2' });
  assert.deepEqual(read({ do: 'focus', pane: 'p2' }), { do: 'focus', pane: 'p2' });
  assert.deepEqual(read({ do: 'move', side: 'down' }), { do: 'move', side: 'down' });
  assert.deepEqual(read({ do: 'resize', split: 's1', ratio: 0.25 }), { do: 'resize', split: 's1', ratio: 0.25 });
  assert.deepEqual(read({ do: 'even', split: 's1' }), { do: 'even', split: 's1' });
  assert.deepEqual(read({ do: 'lift', on: true }), { do: 'lift', on: true });
  assert.deepEqual(read({ do: 'menu', origin: A, x: 10, y: 20 }), { do: 'menu', origin: A, x: 10, y: 20 });
  const refused = [
    null,
    'split',
    { do: 'explode' },
    { do: 'split', side: 'diagonal', origin: A },
    { do: 'split', side: 'right', origin: 'https://example.com' },
    { do: 'split', side: 'right', origin: A, pane: 's1' },
    { do: 'place', pane: 'p1', url: 'https://example.com/' },
    { do: 'place', pane: 'x', url: A + '/' },
    { do: 'close', pane: 4 },
    { do: 'focus' },
    { do: 'move', side: 'north' },
    { do: 'resize', split: 's1', ratio: 1 },
    { do: 'resize', split: 's1', ratio: 0 },
    { do: 'resize', split: 's1', ratio: Number.POSITIVE_INFINITY },
    { do: 'resize', split: 'p1', ratio: 0.5 },
    { do: 'even', split: '' },
    { do: 'lift', on: 'yes' },
    { do: 'menu', origin: A, x: -1, y: 0 },
    { do: 'menu', origin: A, x: 0, y: Number.NaN },
    { do: 'menu', origin: 'https://example.com', x: 0, y: 0 },
  ];
  for (const value of refused) assert.equal(read(value), undefined, inspect(value));
});

/** Any tree a person can make: a page shown, then splits, closes, places and resizes in any order. */
const SIDES: Side[] = ['left', 'right', 'up', 'down'];
const ORIGINS = [A, B, C, 'http://127.0.0.1:4113', 'http://127.0.0.1:4114'];
const step = fc.oneof(
  fc.record({
    kind: fc.constant('split' as const),
    side: fc.constantFrom(...SIDES),
    origin: fc.option(fc.constantFrom(...ORIGINS)),
    at: fc.nat(20),
  }),
  fc.record({ kind: fc.constant('close' as const), at: fc.nat(20) }),
  fc.record({ kind: fc.constant('place' as const), origin: fc.constantFrom(...ORIGINS), at: fc.nat(20) }),
  fc.record({
    kind: fc.constant('resize' as const),
    ratio: fc.double({ min: 0.001, max: 0.999, noNaN: true }),
    at: fc.nat(20),
  }),
);
const trees = fc.array(step, { maxLength: 40 }).map((steps) =>
  steps.reduce(
    (tiles: Tiles, each) => {
      const all = panes(tiles.root);
      const pane = all[each.at % Math.max(1, all.length)]?.id;
      switch (each.kind) {
        case 'split':
          return split(tiles, each.side, each.origin, pane);
        case 'close':
          return closePane(tiles, pane);
        case 'place':
          return pane ? place(tiles, pane, each.origin) : showPage(tiles, each.origin);
        case 'resize': {
          const root = tiles.root;
          return root?.kind === 'split' ? resize(tiles, root.id, each.ratio) : tiles;
        }
      }
    },
    showPage(NO_TILES, A),
  ),
);
const rooms = fc.record({
  x: fc.nat(400),
  y: fc.nat(400),
  width: fc.integer({ min: 0, max: 4000 }),
  height: fc.integer({ min: 0, max: 3000 }),
});

test('for any tree and room, the panes and gaps fill the room exactly and never overlap', () => {
  fc.assert(
    fc.property(trees, rooms, (tiles, room) => {
      const placed = arrange(tiles.root, room);
      const boxes = [...placed.panes.map(({ rect }) => rect), ...placed.separators.map(({ gap }) => gap)];
      const area = boxes.reduce((sum, box) => sum + box.width * box.height, 0);
      if (tiles.root) assert.equal(area, room.width * room.height, 'covering the room, when there are panes');
      for (const box of boxes) {
        assert.ok(box.width >= 0 && box.height >= 0);
        assert.ok(box.x >= room.x && box.y >= room.y);
        assert.ok(box.x + box.width <= room.x + room.width && box.y + box.height <= room.y + room.height);
      }
      for (const [i, one] of boxes.entries())
        for (const other of boxes.slice(i + 1)) {
          const across = Math.min(one.x + one.width, other.x + other.width) - Math.max(one.x, other.x);
          const down = Math.min(one.y + one.height, other.y + other.height) - Math.max(one.y, other.y);
          assert.ok(across <= 0 || down <= 0, 'no two overlap');
        }
      assert.equal(placed.separators.length, Math.max(0, placed.panes.length - 1));
    }),
  );
});

test('for any tree, each page shows once, the focus is a pane, and the tree reads back as it was', () => {
  fc.assert(
    fc.property(trees, (tiles) => {
      const shown = origins(tiles).filter((origin) => origin !== null);
      assert.equal(new Set(shown).size, shown.length, 'no page in two panes');
      assert.ok(panes(tiles.root).length <= MAX_PANES);
      if (tiles.root) assert.ok(panes(tiles.root).some((pane) => pane.id === tiles.focus));
      assert.deepEqual(readTiles(JSON.parse(JSON.stringify(tiles)), asOrigin), tiles);
    }),
  );
});

test('the panes kept before setups are read back only as they should be, to be taken as a setup', (t) => {
  const folder = mkdtempSync(path.join(tmpdir(), 'skalet-tiles-'));
  t.after(() => rmSync(folder, { recursive: true, force: true }));
  const file = path.join(folder, 'skalet-tiles.json');
  assert.deepEqual(loadTiles(file, asOrigin), NOTHING_SAVED, 'no file');
  const tiles = split(showPage(NO_TILES, A), 'right', B);
  writeFileSync(file, JSON.stringify({ version: 1, tiles, visible: true }));
  assert.deepEqual(loadTiles(file, asOrigin), { tiles, visible: true });
  writeFileSync(file, JSON.stringify({ version: 1, tiles: NO_TILES, visible: true }));
  assert.deepEqual(loadTiles(file, asOrigin), NOTHING_SAVED, 'no panes show none');
  for (const text of ['{', 'null', '{"version":2,"tiles":{"root":null},"visible":true}', ' '.repeat(70_000)]) {
    writeFileSync(file, text);
    assert.deepEqual(loadTiles(file, asOrigin), NOTHING_SAVED, text.slice(0, 40));
  }
  writeFileSync(file, JSON.stringify({ version: 1, tiles: { root: { kind: 'pane', id: 'x' } }, visible: true }));
  assert.deepEqual(loadTiles(file, asOrigin), NOTHING_SAVED, 'a tree that is not one');
});

test("a pane kept as an app's place stays when its page closes, and is the one place for that app", () => {
  const two = split(showPage(NO_TILES, A), 'right', B);
  const second = paneWithOrigin(two, B);
  const kept = keep(two, second, { kind: 'app', origin: B });
  assert.equal(paneFor(kept, { kind: 'app', origin: B })?.id, second);
  // Closed, its page leaves the place empty, the pane kept; another page's pane closes as before.
  const closed = dropPage(kept, B);
  assert.deepEqual(origins(closed), [A, null]);
  assert.deepEqual(panes(closed.root)[1]?.place, { kind: 'app', origin: B });
  assert.deepEqual(origins(dropPage(kept, A)), [B]);
  // A page placed there shows in it; the place stays the app's.
  assert.deepEqual(panes(place(closed, second, C).root)[1], {
    kind: 'pane',
    id: second,
    origin: C,
    place: { kind: 'app', origin: B },
  });
  // Kept elsewhere, the first pane is kept for it no more; unkept, the pane stays as any pane.
  const moved = keep(kept, paneWithOrigin(kept, A), { kind: 'app', origin: B });
  assert.equal(panes(moved.root).filter((pane) => pane.place).length, 1);
  assert.deepEqual(panes(unkeep(kept, second).root)[1], { kind: 'pane', id: second, origin: B });
  assert.equal(keep(kept, 'p9', { kind: 'app', origin: C }), kept, 'no such pane: nothing');
  assert.equal(unkeep(kept, 'p9'), kept);
  // Split away from its place, a page leaves the place behind, empty.
  const away = split(kept, 'down', B, paneWithOrigin(kept, A));
  assert.equal(panes(away.root).length, 3);
  assert.deepEqual(panes(away.root).find((pane) => pane.place)?.origin, null);
});

test("a tab's menu keeps its pane as the app's place where panes split, or keeps it no more", () => {
  const two = split(showPage(NO_TILES, A), 'right', B);
  const pane = paneWithOrigin(two, B);
  assert.deepEqual(
    tabMenu(two, B).map(({ label, enabled, checked }) => [label, enabled, checked]),
    [
      ['Split Right', true, undefined],
      ['Split Down', true, undefined],
      ['Keep Here', true, false],
      ['Close Pane', true, undefined],
    ],
  );
  assert.deepEqual(tabMenu(two, B)[2]?.action, { do: 'keep', url: B + '/', pane });
  const kept = keep(two, pane, { kind: 'app', origin: B });
  assert.deepEqual(tabMenu(kept, B)[2], {
    label: 'Keep Here',
    action: { do: 'unkeep', pane },
    enabled: true,
    checked: true,
  });
  assert.deepEqual(
    tabMenu(two, B, false).map(({ label }) => label),
    ['Split Right', 'Split Down', 'Close Pane'],
    'no places one page at a time',
  );
});

test('a place is read only as it should be: an app by its page, or a connector view by their ids, once', () => {
  assert.deepEqual(readPlace({ kind: 'app', origin: A }, asOrigin), { kind: 'app', origin: A });
  assert.deepEqual(readPlace({ kind: 'view', connector: 'mail', view: 'inbox.v1' }, asOrigin), {
    kind: 'view',
    connector: 'mail',
    view: 'inbox.v1',
  });
  for (const value of [
    { kind: 'app', origin: 'https://example.com' },
    { kind: 'view', connector: '../x', view: 'a' },
    { kind: 'view', connector: 'a', view: 'x'.repeat(65) },
    { kind: 'site', origin: A },
    null,
  ])
    assert.equal(readPlace(value, asOrigin), undefined, inspect(value));
  const kept = { root: { kind: 'pane', id: 'p1', origin: null, place: { kind: 'app', origin: A } }, focus: 'p1' };
  assert.deepEqual(readTiles(kept, asOrigin), kept);
  const twice = {
    root: {
      kind: 'split',
      id: 's1',
      dir: 'row',
      ratio: 0.5,
      first: { kind: 'pane', id: 'p1', origin: null, place: { kind: 'app', origin: A } },
      second: { kind: 'pane', id: 'p2', origin: null, place: { kind: 'app', origin: A } },
    },
    focus: 'p1',
  };
  assert.equal(readTiles(twice, asOrigin), undefined, 'one place for an app');
  assert.equal(
    readTiles({ root: { kind: 'pane', id: 'p1', origin: null, place: { kind: 'app' } }, focus: 'p1' }, asOrigin),
    undefined,
  );
});

test('what the launcher asks of places is read only as it should be', () => {
  assert.deepEqual(readAction({ do: 'keep', url: A + '/' }, asOrigin, asUrl), { do: 'keep', url: A + '/' });
  assert.deepEqual(readAction({ do: 'keep', url: A + '/', pane: 'p2', side: 'down' }, asOrigin, asUrl), {
    do: 'keep',
    url: A + '/',
    pane: 'p2',
    side: 'down',
  });
  assert.deepEqual(readAction({ do: 'unkeep', pane: 'p2' }, asOrigin, asUrl), { do: 'unkeep', pane: 'p2' });
  for (const value of [
    { do: 'keep' },
    { do: 'keep', url: 'https://example.com/' },
    { do: 'keep', url: A + '/', pane: 's1' },
    { do: 'keep', url: A + '/', side: 'middle' },
    { do: 'unkeep' },
    { do: 'unkeep', pane: 'x' },
  ])
    assert.equal(readAction(value, asOrigin, asUrl), undefined, inspect(value));
});

/** The id of the pane that shows origin. */
function paneWithOrigin(tiles: Tiles, origin: string): string {
  const pane = panes(tiles.root).find((each) => each.origin === origin);
  assert.ok(pane, origin);
  return pane.id;
}

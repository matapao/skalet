import assert from '../../testing/assert.ts';
import test from '../../testing/runner.ts';
import fc from '../../testing/vendor/fast-check.js';
import { arrange, neighbour, tabMenu, GAP, MIN_PANE, type Pane, type Tile, type Tiles } from './tiles.ts';

const A = 'http://127.0.0.1:4110',
  B = 'http://127.0.0.1:4111',
  C = 'http://127.0.0.1:4112';
const ROOM = { x: 0, y: 56, width: 1280, height: 804 };
const first: Pane = { kind: 'pane', id: 'p1', origin: A },
  second: Pane = { kind: 'pane', id: 'p2', origin: B };
const two = { root: { kind: 'split', id: 's1', dir: 'row', ratio: 0.5, first, second }, focus: 'p2' } as const;
const three = {
  root: {
    ...two.root,
    second: {
      kind: 'split',
      id: 's2',
      dir: 'column',
      ratio: 0.5,
      first: second,
      second: { kind: 'pane', id: 'p3', origin: C },
    },
  },
  focus: 'p3',
} as const;
const trees = fc.letrec<{ tree: Tile }>((tie) => ({
  tree: fc.oneof(
    { maxDepth: 5 },
    fc.constant(first),
    fc.record({
      kind: fc.constant('split' as const),
      id: fc.constant('s1'),
      dir: fc.constantFrom('row' as const, 'column' as const),
      ratio: fc.double({ min: 0.01, max: 0.99, noNaN: true }),
      first: tie('tree'),
      second: tie('tree'),
    }),
  ),
})).tree;
test('the panes fill the room exactly, a gap of GAP between them, and keep MIN_PANE while the room allows it', () => {
  const tiles = three;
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
  const squeezed = arrange({ ...tiles.root, ratio: 0.01 }, ROOM);
  assert.equal(squeezed.panes[0]?.rect.width, MIN_PANE, 'never narrower than MIN_PANE while there is room');
  const tiny = arrange(tiles.root, { x: 0, y: 0, width: 3, height: 3 });
  assert.ok(
    tiny.panes.every(({ rect }) => rect.width >= 0 && rect.height >= 0),
    'a tiny room leaves no pane below 0',
  );
  assert.deepEqual(arrange(null, ROOM), { panes: [], separators: [] });
});

test('the focus walks to the pane beside, by side, and nowhere past the edge', () => {
  const tiles = three;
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
  const tiles = two;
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

const rooms = fc.record({
  x: fc.nat(400),
  y: fc.nat(400),
  width: fc.integer({ min: 0, max: 4000 }),
  height: fc.integer({ min: 0, max: 3000 }),
});

test('for any tree and room, the panes and gaps fill the room exactly and never overlap', () => {
  fc.assert(
    fc.property(trees, rooms, (tiles, room) => {
      const placed = arrange(tiles, room);
      const boxes = [...placed.panes.map(({ rect }) => rect), ...placed.separators.map(({ gap }) => gap)];
      const area = boxes.reduce((sum, box) => sum + box.width * box.height, 0);
      if (tiles) assert.equal(area, room.width * room.height, 'covering the room, when there are panes');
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

test("a tab's menu keeps its pane as the app's place where panes split, or keeps it no more", () => {
  const pane = 'p2';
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
  const kept: Tiles = { ...two, root: { ...two.root, second: { ...second, place: { kind: 'app', origin: B } } } };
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

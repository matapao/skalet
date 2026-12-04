import assert from '../testing/assert.ts';
import { test } from '../testing/runner.ts';
import {
  dropAction,
  dropAppAction,
  focusedPane,
  ratioAt,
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

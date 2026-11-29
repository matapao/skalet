// Where an app's page shows in the main window (layout.ts): below the launcher's bar and left of its sidebar, at the
// launcher's zoom, in whole pixels, never outside the window; and the room the launcher says they take.
import assert from 'node:assert/strict';
import test from 'node:test';
import { inspect } from 'node:util';
import { frame, readInset } from '../src/layout.js';

test('a page fills the window below the bar and left of the sidebar', () => {
  const content = { width: 1280, height: 860 };
  assert.deepEqual(frame(content, { top: 56, right: 0 }, 1), { x: 0, y: 56, width: 1280, height: 804 });
  assert.deepEqual(frame(content, { top: 56, right: 400 }, 1), { x: 0, y: 56, width: 880, height: 804 });
});

test("the launcher's CSS pixels are Electron's at its zoom, rounded up so the page never covers the bar's edge", () => {
  const content = { width: 1280, height: 860 };
  assert.deepEqual(frame(content, { top: 56, right: 400 }, 1.25), { x: 0, y: 70, width: 780, height: 790 });
  assert.deepEqual(frame(content, { top: 56.2, right: 0.1 }, 1), { x: 0, y: 57, width: 1279, height: 803 });
  for (const zoom of [0, -1, Number.NaN, Number.POSITIVE_INFINITY])
    assert.deepEqual(
      frame(content, { top: 56, right: 0 }, zoom),
      { x: 0, y: 56, width: 1280, height: 804 },
      String(zoom),
    );
});

test('a bar or sidebar larger than the window leaves the page no room, and no less', () => {
  assert.deepEqual(frame({ width: 300, height: 200 }, { top: 500, right: 900 }, 1), {
    x: 0,
    y: 200,
    width: 0,
    height: 0,
  });
  assert.deepEqual(frame({ width: 0, height: 0 }, { top: 56, right: 0 }, 1), { x: 0, y: 0, width: 0, height: 0 });
});

test('the room is taken only in finite, non-negative numbers, and never as more than any screen has', () => {
  assert.deepEqual(readInset(56, 0), { top: 56, right: 0 });
  assert.deepEqual(readInset(56.5, 400), { top: 56.5, right: 400 });
  assert.deepEqual(readInset(1e12, 1e12), { top: 100_000, right: 100_000 });
  const refused = [
    [-1, 0],
    [0, -1],
    [Number.NaN, 0],
    [0, Number.POSITIVE_INFINITY],
    ['56', 0],
    [56, null],
    [undefined, undefined],
    [{}, 0],
  ];
  for (const [top, right] of refused) assert.equal(readInset(top, right), undefined, inspect([top, right]));
});

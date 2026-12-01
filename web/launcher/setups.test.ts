// The desktop app's window setups as the launcher shows them (setups.ts): what the shell says, taken only as it should
// be, for any value (fast-check); a setup moved up or down, never past either end; and whether one more can be added.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { inspect } from 'node:util';
import fc from 'fast-check';
import { canAdd, moveBy, NO_SETUPS, readSetups, type SetupsView } from './setups.ts';

const told: SetupsView = {
  list: [
    { id: 'w1', name: 'Single', kind: 'single' },
    { id: 'w2', name: 'Multi', kind: 'multi' },
  ],
  current: 'w2',
  start: 'last',
  bar: 'bottom',
};

test('the setups the shell tells are taken as they are; a start or bar out of shape is the usual', () => {
  assert.deepEqual(readSetups(told), told);
  assert.deepEqual(readSetups({ ...told, start: 'w1' }).start, 'w1');
  assert.deepEqual(readSetups({ ...told, start: 'w7', bar: 'left' }), { ...told, start: 'last', bar: 'top' });
});

test('setups out of shape are none, as a shell from before setups tells none', () => {
  for (const value of [
    undefined,
    null,
    { ...told, list: [] },
    { ...told, current: 'w9' },
    { ...told, list: [...told.list, told.list[0]] },
    { ...told, list: [{ id: 'x', name: 'a', kind: 'single' }] },
    { ...told, list: [{ id: 'w1', name: '', kind: 'single' }] },
    { ...told, list: [{ id: 'w1', name: 'x'.repeat(33), kind: 'single' }] },
    { ...told, list: [{ id: 'w1', name: 'a', kind: 'grid' }] },
    { ...told, list: Array.from({ length: 10 }, (_, n) => ({ id: `w${String(n + 1)}`, name: 'a', kind: 'multi' })) },
  ])
    assert.deepEqual(readSetups(value), NO_SETUPS, inspect(value, { depth: 3 }));
});

test('for any value, the setups are read as some, the one shown among them, or none, and never throw', () => {
  fc.assert(
    fc.property(fc.anything(), (value) => {
      const setups = readSetups(value);
      if (setups.list.length > 0) assert.ok(setups.list.some((setup) => setup.id === setups.current));
    }),
  );
});

test('a setup moves up or down one place, never past either end; and one more is added only below the bound', () => {
  assert.deepEqual(moveBy(told, 'w2', -1), { do: 'move', setup: 'w2', to: 0 });
  assert.deepEqual(moveBy(told, 'w1', 1), { do: 'move', setup: 'w1', to: 1 });
  assert.equal(moveBy(told, 'w1', -1), undefined);
  assert.equal(moveBy(told, 'w2', 1), undefined);
  assert.equal(moveBy(told, 'w9', 1), undefined);
  assert.equal(canAdd(told), true);
  const nine = {
    ...told,
    list: Array.from({ length: 9 }, (_, n) => ({ id: `w${String(n + 1)}`, name: 'a', kind: 'multi' as const })),
  };
  assert.equal(canAdd(nine), false);
});

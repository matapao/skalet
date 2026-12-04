import assert from '../testing/assert.ts';
import { test } from '../testing/runner.ts';
import { canAdd, moveBy, type SetupsView } from './setups.ts';

const told: SetupsView = {
  list: [
    { id: 'w1', name: 'Single', kind: 'single' },
    { id: 'w2', name: 'Multi', kind: 'multi' },
  ],
  current: 'w2',
  start: 'last',
  bar: 'bottom',
};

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

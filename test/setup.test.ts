// What every test process starts with (test/setup.ts): UTC, and fast-check's fixed seed.
import assert from 'node:assert/strict';
import test from 'node:test';
import fc from 'fast-check';

test('the tests run in UTC', () => {
  assert.equal(Intl.DateTimeFormat().resolvedOptions().timeZone, 'UTC');
  assert.equal(new Date(0).getHours(), 0);
});

test('fast-check draws from a fixed seed, FC_SEED when it is set', () => {
  assert.equal(fc.readConfigureGlobal().seed, Number(process.env.FC_SEED ?? 2026));
});

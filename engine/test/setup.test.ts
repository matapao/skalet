// What every test process of the engine starts with (setup.ts): UTC, and no Web Storage.
import assert from 'node:assert/strict';
import { test } from 'node:test';

test('the tests run in UTC', () => {
  assert.equal(Intl.DateTimeFormat().resolvedOptions().timeZone, 'UTC');
  assert.equal(new Date(0).getHours(), 0);
});

test('no test shares Web Storage with the next', () => {
  const g = globalThis as { sessionStorage?: unknown; localStorage?: unknown };
  assert.equal(g.sessionStorage, undefined);
  assert.equal(g.localStorage, undefined);
});

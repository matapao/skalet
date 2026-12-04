// Browser assertions for Skalet's contract tests.
import { assert } from './vendor/chai.js';
type Expected = RegExp | ((error: unknown) => boolean) | (new (...args: never[]) => Error) | Record<string, unknown>;
function matches(error: unknown, expected?: Expected): void {
  if (!expected) return;
  if (expected instanceof RegExp) return assert.match(String(error), expected);
  if (typeof expected === 'function') {
    if (expected === Error || expected.prototype instanceof Error) return assert.instanceOf(error, expected);
    return assert.isTrue((expected as (value: unknown) => boolean)(error));
  }
  assert.include(error, expected);
}
export default {
  ok: assert.isOk, equal: assert.strictEqual, notEqual: assert.notStrictEqual, match: assert.match,
  deepEqual: assert.deepEqual, deepStrictEqual: assert.deepEqual,
  throws(fn: () => unknown, expected?: Expected) {
    try { fn(); } catch (error) { matches(error, expected); return; }
    throw new Error('Expected an exception');
  },
  async rejects(promise: Promise<unknown> | (() => Promise<unknown>), expected?: Expected) {
    try { await (typeof promise === 'function' ? promise() : promise); } catch (error) { matches(error, expected); return; }
    throw new Error('Expected a rejection');
  },
};

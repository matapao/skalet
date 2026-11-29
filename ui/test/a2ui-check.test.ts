// A2UI messages checked as A2UI checks them, bounded first: a batch an agent sends, and a message a window sends back.
// What is too large, too deep or not JSON is refused before A2UI's schema walks it; what A2UI refuses is said, the
// first issues of it, each at its place.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fc from 'fast-check';
import { checkClientMessage, checkMessages, clientSurfaceOf, jsonLength, MAX_BATCH_CHARS } from '../src/a2ui-check.js';
import { MAX_SURFACE_NODES, withinSurfaceLimits } from '../src/surface-limits.js';
import { BASIC_CATALOG, surfaceOf } from '../src/catalog-id.js';

test("a batch A2UI takes is taken, as a copy; one it refuses is said at each message's place, the first issues alone", () => {
  const surface = surfaceOf('s', BASIC_CATALOG, [{ id: 'root', component: 'Text', text: 'hi' }], { a: 1 });
  const taken = checkMessages(surface);
  assert.ok(taken.ok);
  assert.deepEqual(taken.value, surface);
  assert.notEqual(taken.value[0], surface[0], 'a copy: the agent keeps its own');
  assert.deepEqual(checkMessages({ messages: surface }), { ok: false, errors: ['/: a list of A2UI messages'] });
  const wrong = checkMessages(Array.from({ length: 20 }, () => ({ version: 'v0.9', createSurface: {} })));
  assert.ok(!wrong.ok);
  assert.ok(wrong.errors.length <= 8 && wrong.errors.every((e) => /^\/\d+/.test(e)), wrong.errors.join('\n'));
});

test('a batch over the limits is refused before A2UI parses it: too long as JSON, too many nodes, too deep, or not JSON', () => {
  const tooLong = [{ version: 'v0.9', deleteSurface: { surfaceId: 'x'.repeat(MAX_BATCH_CHARS) } }];
  const limits = ['/: the messages exceed the rendering limits; send fewer, or a smaller surface'];
  assert.deepEqual(checkMessages(tooLong), { ok: false, errors: limits });
  let deep: Record<string, unknown> = {};
  for (let i = 0; i < 70; i++) deep = { deep };
  assert.deepEqual(checkMessages([{ version: 'v0.9', updateDataModel: { surfaceId: 's', path: '/', value: deep } }]), {
    ok: false,
    errors: limits,
  });
  assert.equal(
    withinSurfaceLimits(Array.from({ length: 9000 }, () => 1)),
    false,
    'a list longer than A2UI is let draw',
  );
  assert.equal(
    withinSurfaceLimits({ rows: Array.from({ length: 8000 }, () => ({ a: [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12] })) }),
    false,
    `more than ${MAX_SURFACE_NODES} nodes`,
  );
  assert.equal(withinSurfaceLimits({ a: [1, { b: 'c' }] }), true);
  assert.equal(jsonLength(1n), Infinity);
  const circular: Record<string, unknown> = {};
  circular.self = circular;
  assert.equal(jsonLength(circular), Infinity);
  assert.equal(jsonLength(undefined), Infinity, 'nothing is not JSON');
});

test("a window's message back is A2UI's action or error, small, about a surface", () => {
  const action = {
    version: 'v0.9',
    action: { name: 'go', surfaceId: 's', sourceComponentId: 'b', timestamp: '2026-11-29T12:00:00Z', context: {} },
  };
  const taken = checkClientMessage(action);
  assert.ok(taken.ok);
  assert.equal(clientSurfaceOf(taken.value), 's');
  const error = { version: 'v0.9', error: { code: 'VALIDATION_FAILED', surfaceId: 't', path: '/x', message: 'no' } };
  const errorTaken = checkClientMessage(error);
  assert.ok(errorTaken.ok);
  assert.equal(clientSurfaceOf(errorTaken.value), 't');
  assert.equal(clientSurfaceOf({ version: 'v0.9' }), undefined);
  assert.deepEqual(
    checkClientMessage({ ...action, action: { ...action.action, context: { big: 'x'.repeat(64_001) } } }),
    {
      ok: false,
      errors: ['/: the message exceeds the limits'],
    },
  );
  assert.equal(checkClientMessage({ version: 'v0.9', action: { name: 'go' } }).ok, false);
});

test('for any JSON, a check never throws: it takes the batch, or says why not', () => {
  fc.assert(
    fc.property(fc.jsonValue({ maxDepth: 4 }), (value) => {
      const batch = checkMessages(Array.isArray(value) ? value : [value]);
      assert.ok(batch.ok || batch.errors.length > 0);
      const back = checkClientMessage(value);
      assert.ok(back.ok || back.errors.length > 0);
    }),
    { numRuns: 300 },
  );
});

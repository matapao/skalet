// The pages' reading of Skalet's answers (api.ts), for any answer: a success's JSON as it is, a failure as Skalet's own
// message when it sent one, and anything that is not JSON refused. Property-based, with fast-check.
import assert from '../testing/assert.ts';
import test from '../testing/runner.ts';
import fc from '../testing/vendor/fast-check.js';
import { api, readAnswer } from './api.ts';

const success = fc.integer({ min: 200, max: 299 });
const failure = fc.oneof(fc.integer({ min: 100, max: 199 }), fc.integer({ min: 300, max: 599 }));
const status = fc.integer({ min: 100, max: 599 });
/** Text JSON.parse refuses. */
const notJson = fc.string({ minLength: 1 }).filter((text) => {
  try {
    JSON.parse(text);
    return false;
  } catch {
    return true;
  }
});

const refusal = (wanted: number, message: string) => (error: unknown) =>
  error instanceof Error && error.message === message && 'status' in error && error.status === wanted;

test("a success's JSON is the answer, as JSON reads it, and no body is null", () => {
  fc.assert(
    fc.property(success, fc.jsonValue(), (code, value) => {
      const text = JSON.stringify(value);
      assert.deepEqual(readAnswer(code, text), JSON.parse(text));
    }),
  );
  fc.assert(fc.property(success, (code) => readAnswer(code, '') === null));
});

test("a failure carries Skalet's own message when its answer has one", () => {
  fc.assert(
    fc.property(failure, fc.string(), fc.dictionary(fc.string(), fc.jsonValue()), (code, message, rest) => {
      const text = JSON.stringify({ ...rest, error: message });
      assert.throws(() => readAnswer(code, text), refusal(code, message));
    }),
  );
});

test('a failure without a message of its own says that Skalet could not complete the request', () => {
  const unsaid = fc.jsonValue().filter((value) => {
    const said = value !== null && typeof value === 'object' && !Array.isArray(value) && 'error' in value;
    return !said || typeof value.error !== 'string';
  });
  fc.assert(
    fc.property(failure, unsaid, (code, value) => {
      const text = JSON.stringify(value);
      assert.throws(() => readAnswer(code, text), refusal(code, 'Skalet could not complete that request.'));
    }),
  );
  assert.throws(() => readAnswer(500, ''), refusal(500, 'Skalet could not complete that request.'));
});

test('an answer that is not JSON is refused, whatever its status', () => {
  fc.assert(
    fc.property(status, notJson, (code, text) => {
      assert.throws(() => readAnswer(code, text), refusal(code, 'Skalet sent an answer that is not JSON.'));
    }),
  );
});

test('a call is a GET without a body, and a POST of JSON with one, unless it names its method', async (t) => {
  const calls: { path: string; init: RequestInit | undefined }[] = [];
  t.mock.method(globalThis, 'fetch', async (path: string, init?: RequestInit) => {
    calls.push({ path, init });
    return Response.json({ ok: true });
  });
  assert.deepEqual(await api('/api/health'), { ok: true });
  await api('/api/settings', { lan: true });
  await api('/api/apps/x', undefined, 'DELETE');
  assert.deepEqual(calls, [
    { path: '/api/health', init: { method: 'GET', headers: new Headers(), redirect: 'error' } },
    {
      path: '/api/settings',
      init: {
        method: 'POST',
        redirect: 'error',
        headers: new Headers({ 'content-type': 'application/json' }),
        body: '{"lan":true}',
      },
    },
    { path: '/api/apps/x', init: { method: 'DELETE', headers: new Headers(), redirect: 'error' } },
  ]);
});

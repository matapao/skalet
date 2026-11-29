// The models of the owner's inference endpoints an app's runtimes may use (inference.ts), as app.inference() gives
// them: inside a Skalet from SKALET_INFERENCE and each key's own variable, read as the app starts; on its own as the app
// gives them. And the reading itself, which answers or refuses, whatever it is given (fast-check).
import assert from 'node:assert/strict';
import { test } from 'node:test';
import fc from 'fast-check';
import { readInference, skaletApp } from '../src/index.ts';

const ENV = {
  SKALET_VERSION: '0.1.0',
  SKALET_APP_ID: 'notes',
  SKALET_APP_VERSION: '1.2.0',
  SKALET_APP_DIR: '/data/apps/notes/1.2.0',
  SKALET_APP_DATA: '/data/app-data/notes',
  SKALET_APP_PRIVATE: '/account/apps/notes',
  SKALET_PROXY_TOKEN: 'stand-in-proxy-token',
};
const local = {
  provider: 'a1b2c3d4e5',
  name: 'Ollama',
  url: 'http://127.0.0.1:11434',
  model: 'gpt-oss:20b',
  contextTokens: 131072,
  supported: true,
};
const gateway = {
  provider: 'f6e5d4c3b2',
  name: 'Team gateway',
  url: 'https://gateway.example.com/anthropic',
  model: 'claude-sonnet-4-5',
  supported: true,
  keyVariable: 'SKALET_INFERENCE_KEY_F6E5D4C3B2',
};

test("inside a Skalet, each runtime's models come with its default and each endpoint's key, and only those it was given", () => {
  const given = { codex: { ...local, allowed: [local] }, 'claude-code': { allowed: [gateway] } };
  const app = skaletApp({
    ...ENV,
    SKALET_INFERENCE: JSON.stringify(given),
    SKALET_INFERENCE_KEY_F6E5D4C3B2: 'stand-in-key',
  });
  assert.deepEqual(app.inference('codex'), { default: local, allowed: [local] });
  const { keyVariable: _named, ...withoutVariable } = gateway;
  assert.deepEqual(app.inference('claude-code'), { allowed: [{ ...withoutVariable, key: 'stand-in-key' }] });
  assert.equal(skaletApp(ENV).inference('codex'), undefined, "none: the runtime's own default");
  assert.throws(
    () => skaletApp({ ...ENV, SKALET_INFERENCE: JSON.stringify(given) }),
    /key is in SKALET_INFERENCE_KEY_F6E5D4C3B2, which isn't set/,
  );
  assert.throws(() => skaletApp({ ...ENV, SKALET_INFERENCE: '{"codex":{}}' }), /has no allowed models/);
});

test('on its own, an app gives each runtime its models itself', () => {
  const own = {
    id: 'notes',
    version: '1.2.0',
    data: '/srv/data',
    private: '/srv/private',
    listeners: { main: { host: '127.0.0.1', port: 8080, url: 'http://127.0.0.1:8080' } },
    inference: { codex: { default: local, allowed: [local] } },
  };
  const app = skaletApp({}, own);
  assert.deepEqual(app.inference('codex'), { default: local, allowed: [local] });
  assert.equal(app.inference('claude-code'), undefined);
});

test('whatever it is given, the reading answers with runtimes of checked models, or refuses in its own words', () => {
  const arbitrary = fc.oneof(
    fc.string(),
    fc.json(),
    fc
      .record({ codex: fc.record({ allowed: fc.array(fc.anything(), { maxLength: 3 }) }) })
      .map((v) => JSON.stringify(v)),
  );
  fc.assert(
    fc.property(arbitrary, (text) => {
      try {
        for (const set of Object.values(readInference(text, {}))) {
          assert.ok(set && Array.isArray(set.allowed));
          for (const one of set.allowed) assert.ok(one.url.startsWith('http') && one.model.length > 0);
        }
      } catch (err) {
        assert.ok(err instanceof TypeError, String(err));
        assert.match(err.message, /^SKALET_INFERENCE/);
      }
    }),
  );
});

import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import path from 'node:path';
import { test } from 'node:test';
import {
  AgentRuntime,
  claudeInferenceEnv,
  codexInferenceSettings,
  inferenceFor,
  readInference,
} from '@skalet/core/runtime';
import { codexHome, fakeClaude, fakeCodex, host, inFolder, spec } from './support-runtime.mjs';

// Where a run's model runs when not on its agent's maker's: a model of an inference endpoint the person added, as
// SKALET_INFERENCE gives it with its key in a variable of its own, checked, chosen for each run from what its runtime
// may use, and applied through each agent's own settings only, the same way for every endpoint. With none, a run is as
// it always was.

const local = {
  provider: 'a1b2c3d4e5',
  name: 'Ollama on this computer',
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
  contextTokens: 200000,
  supported: true,
};
const qwen = { ...local, model: 'qwen3-coder:30b', supported: false };
const sentTo = (log) =>
  readFileSync(log, 'utf8')
    .trim()
    .split('\n')
    .map((line) => JSON.parse(line));

test('what each runtime may use is read as the host writes it, each key from the variable it names', () => {
  assert.deepEqual(readInference(undefined), {});
  const keyed = { ...gateway, keyVariable: 'SKALET_INFERENCE_KEY_F6E5D4C3B2' };
  const text = JSON.stringify({ 'claude-code': { ...keyed, allowed: [qwen, keyed] }, codex: { allowed: [local] } });
  const sets = readInference(text, { SKALET_INFERENCE_KEY_F6E5D4C3B2: 'sk-team' });
  const withKey = { ...gateway, key: 'sk-team' };
  assert.deepEqual(sets, {
    'claude-code': { default: withKey, allowed: [qwen, withKey] },
    codex: { allowed: [local] },
  });
  for (const [bad, says] of [
    ['{', /isn't JSON/],
    ['[]', /isn't an object of runtimes/],
    ['{"codex":{}}', /has no allowed models/],
    [JSON.stringify({ codex: { allowed: [{ ...local, url: 'http://x?y' }] } }), /url isn't an endpoint's address/],
    [JSON.stringify({ codex: { allowed: [{ ...local, supported: 'yes' }] } }), /supported isn't true or false/],
    [JSON.stringify({ codex: { allowed: [{ ...local, contextTokens: 0 }] } }), /contextTokens isn't a count/],
    [JSON.stringify({ codex: { allowed: [{ ...local, name: '' }] } }), /name isn't a string/],
    [
      JSON.stringify({ codex: { allowed: [{ ...local, keyVariable: 'lower' }] } }),
      /keyVariable isn't a variable's name/,
    ],
    [JSON.stringify({ codex: { allowed: [keyed] } }), /key is in SKALET_INFERENCE_KEY_F6E5D4C3B2, which isn't set/],
    [JSON.stringify({ codex: { ...local, allowed: [qwen] } }), /default isn't one of its allowed models/],
  ])
    assert.throws(() => readInference(bad, {}), says, bad);
});

test('a run uses the model it asks for, if its runtime may use it, else its default, else its agent its own', () => {
  const set = { default: local, allowed: [qwen, local] };
  assert.equal(inferenceFor(set, undefined), local);
  assert.equal(inferenceFor({ allowed: [qwen] }, undefined), undefined);
  assert.equal(inferenceFor(undefined, undefined), undefined);
  const keyed = { ...gateway, key: 'sk-team' };
  assert.equal(inferenceFor({ allowed: [keyed] }, { ...gateway }), keyed, "the host's, with its key");
  assert.match(
    inferenceFor(set, gateway),
    /^claude-sonnet-4-5 at https:\/\/gateway\.example\.com\/anthropic isn't one/,
  );
  assert.match(inferenceFor(undefined, local), /isn't one of the models this runtime may use/);
});

test("Claude Code is given its own variables for an endpoint's model, its key or a placeholder, and no one's own key", () => {
  assert.deepEqual(claudeInferenceEnv(qwen), {
    add: {
      ANTHROPIC_BASE_URL: 'http://127.0.0.1:11434',
      ANTHROPIC_AUTH_TOKEN: 'local',
      ANTHROPIC_MODEL: 'qwen3-coder:30b',
      ANTHROPIC_DEFAULT_HAIKU_MODEL: 'qwen3-coder:30b',
      ANTHROPIC_DEFAULT_SONNET_MODEL: 'qwen3-coder:30b',
      ANTHROPIC_DEFAULT_OPUS_MODEL: 'qwen3-coder:30b',
      CLAUDE_CODE_SUBAGENT_MODEL: 'qwen3-coder:30b',
      CLAUDE_CODE_ATTRIBUTION_HEADER: '0',
      CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS: '1',
      CLAUDE_CODE_MAX_CONTEXT_TOKENS: '131072',
    },
    remove: ['ANTHROPIC_API_KEY'],
  });
  assert.equal(claudeInferenceEnv({ ...gateway, key: 'sk-team' }).add.ANTHROPIC_AUTH_TOKEN, 'sk-team');
  // A key never reaches the agent's commands: Claude Code's scrub is on whenever there is one, and only then.
  assert.equal(claudeInferenceEnv({ ...gateway, key: 'sk-team' }).add.CLAUDE_CODE_SUBPROCESS_ENV_SCRUB, '1');
  assert.equal('CLAUDE_CODE_SUBPROCESS_ENV_SCRUB' in claudeInferenceEnv(qwen).add, false, 'no key, nothing to hide');
  const { contextTokens: _unknown, ...noContext } = qwen;
  assert.equal('CLAUDE_CODE_MAX_CONTEXT_TOKENS' in claudeInferenceEnv(noContext).add, false);
});

test('Codex is given every endpoint the same way: a provider of the host’s naming over Responses, its key by env_key', () => {
  assert.deepEqual(codexInferenceSettings(local), {
    model_provider: 'core_local',
    model_providers: {
      core_local: { name: 'Ollama on this computer', base_url: 'http://127.0.0.1:11434/v1', wire_api: 'responses' },
    },
    model_context_window: 131072,
  });
  const keyed = codexInferenceSettings({ ...gateway, contextTokens: undefined }, 'CORE_VALUE_0');
  assert.deepEqual(keyed.model_providers.core_local, {
    name: 'Team gateway',
    base_url: 'https://gateway.example.com/anthropic/v1',
    wire_api: 'responses',
    env_key: 'CORE_VALUE_0',
  });
  assert.equal('model_context_window' in keyed, false);
});

test('a run of Claude Code on an endpoint starts with those variables, that model and the endpoint’s key only', () =>
  inFolder(async (dir) => {
    const log = path.join(dir, 'agent.jsonl');
    const agent = fakeClaude({ FAKE_CLAUDE_LOG: log, ANTHROPIC_API_KEY: 'sk-the-persons-own' });
    const keyed = { ...qwen, key: 'sk-endpoint' };
    const r = await new AgentRuntime(agent, host, { inference: { default: keyed, allowed: [keyed] } }).run(
      spec({ cwd: dir, effort: 'high' }),
      () => undefined,
    ).done;
    assert.equal(r.ok, true, r.error);
    const started = sentTo(log).find((e) => e.what === 'started').data;
    assert.equal(started.model, 'qwen3-coder:30b');
    assert.equal(started.inference.ANTHROPIC_BASE_URL, 'http://127.0.0.1:11434');
    assert.equal(started.inference.ANTHROPIC_AUTH_TOKEN, 'sk-endpoint');
    assert.equal(started.inference.CLAUDE_CODE_MAX_CONTEXT_TOKENS, '131072');
    assert.equal(started.inference.ANTHROPIC_API_KEY, undefined);
    assert.equal(started.args.includes('sk-endpoint'), false, 'never on its command line');
    assert.equal(started.args.includes('--effort'), false, 'no effort a local server may refuse');
    // Without one, it is as it always was: its own sign-in, its own model.
    const plain = path.join(dir, 'plain.jsonl');
    const own = await new AgentRuntime(fakeClaude({ FAKE_CLAUDE_LOG: plain }), host).run(
      spec({ cwd: dir }),
      () => undefined,
    ).done;
    assert.equal(own.ok, true, own.error);
    const ownStart = sentTo(plain).find((e) => e.what === 'started').data;
    assert.equal(ownStart.inference.ANTHROPIC_BASE_URL, undefined);
    assert.notEqual(ownStart.model, 'qwen3-coder:30b');
  }));

test("a run of Codex on an endpoint starts with Codex's own provider settings, its key in a value, never on its command line; one it may not use isn't run", () =>
  inFolder(async (dir) => {
    const log = path.join(dir, 'codex.jsonl');
    const keyed = { ...gateway, model: 'gpt-5-team', key: 'sk-team' };
    const runtime = new AgentRuntime(fakeCodex(codexHome, { FAKE_CODEX_LOG: log }), host, {
      inference: { default: local, allowed: [local, keyed] },
    });
    const first = await runtime.run(spec({ cwd: dir }), () => undefined).done;
    assert.equal(first.ok, true, first.error);
    const second = await runtime.run(spec({ cwd: dir, inference: { ...keyed, key: undefined } }), () => undefined).done;
    assert.equal(second.ok, true, second.error);
    const [onLocal, onGateway] = sentTo(log)
      .filter((e) => e.what === 'exec')
      .map((e) => e.data);
    assert.equal(onLocal.model, 'gpt-oss:20b');
    assert.ok(onLocal.configs.includes('model_provider="core_local"'), onLocal.configs.join('\n'));
    assert.ok(
      onLocal.configs.includes(
        'model_providers={ core_local = { name = "Ollama on this computer", base_url = "http://127.0.0.1:11434/v1", wire_api = "responses" } }',
      ),
      onLocal.configs.join('\n'),
    );
    assert.ok(onLocal.configs.includes('model_context_window=131072'));
    assert.deepEqual(onLocal.values, {});
    assert.equal(onGateway.model, 'gpt-5-team');
    assert.ok(
      onGateway.configs.includes(
        'model_providers={ core_local = { name = "Team gateway", base_url = "https://gateway.example.com/anthropic/v1", wire_api = "responses", env_key = "CORE_VALUE_0" } }',
      ),
      onGateway.configs.join('\n'),
    );
    assert.deepEqual(onGateway.values, { CORE_VALUE_0: 'sk-team' }, "the host's key, as it was allowed");
    assert.equal(
      onGateway.args.some((arg) => arg.includes('sk-team')),
      false,
    );
    const refused = await runtime.run(spec({ cwd: dir, inference: qwen }), () => undefined).done;
    assert.equal(refused.ok, false);
    assert.match(refused.error, /isn't one of the models this runtime may use/);
    assert.equal(sentTo(log).filter((e) => e.what === 'exec').length, 2, 'it never started');
  }));

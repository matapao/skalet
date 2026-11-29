// The engine's runtimes on the core's own runtimes, as Skalet hands them over, with no runtime found on this device: no
// program runs, both say so in Skalet's words, and a turn on either ends at once with them. One whose folder Skalet
// didn't hand over can't run at all. No test here calls a runtime.
import assert from 'node:assert/strict';
import { mkdtempSync, readdirSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test, type TestContext } from 'node:test';
import { localRuntimes, SYSTEM_PROMPT } from '../src/agents.ts';
import { ClaudeSdk } from '../src/claude-sdk.ts';
import type { Environment } from '../src/environment.ts';
import { AUTH, Events, postTurn, startEngine, turnBody } from './support.ts';

const NOT_FOUND = {
  'claude-code': "Claude Code isn't on this device, or Skalet hasn't found it: see Skalet's settings, under Runtimes.",
  codex:
    "Codex wasn't found on this computer. Install it, or show Skalet where it is, in Skalet's settings, under Runtimes.",
};

/** Skalet's environment for the engine, with the runtimes' folders it hands over, and no runtime found. */
function handedOver(t: TestContext, homes: { claude?: boolean; codex?: boolean } = { claude: true, codex: true }) {
  const root = mkdtempSync(join(tmpdir(), 'skalet-engine-agents-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  for (const name of ['SKALET_CLAUDE_PATH', 'SKALET_CODEX_PATH']) {
    const was = process.env[name];
    Reflect.deleteProperty(process.env, name);
    t.after(() => {
      if (was !== undefined) process.env[name] = was;
    });
  }
  const env: Environment = {
    host: '127.0.0.1',
    port: 1,
    proxyToken: 'unused',
    privateFolder: root,
    version: '0.1.0',
    exitWithStdin: false,
    tools: { url: 'http://127.0.0.1:4100/mcp', token: 'unused' },
    ...(homes.claude ? { claudeHome: join(root, 'claude') } : {}),
    ...(homes.codex ? { codexHome: join(root, 'codex') } : {}),
    inference: {},
  };
  return { env, root, sdk: new ClaudeSdk(join(root, 'claude-agent-sdk'), { pin: null }) };
}

test("with no runtime found, both are unready in Skalet's words, and a turn on either ends at once with them", async (t) => {
  const { env, root, sdk } = handedOver(t);
  const engine = await startEngine(
    t,
    localRuntimes(env, sdk, () => undefined),
  );
  const listed = (await (await fetch(`${engine.url}/runtimes`, { headers: AUTH })).json()) as {
    runtimes: { id: 'claude-code' | 'codex'; ready: boolean; signIn: boolean; detail?: string }[];
  };
  assert.deepEqual(
    listed.runtimes.map(({ id, ready, signIn, detail }) => ({ id, ready, signIn, detail })),
    [
      { id: 'claude-code', ready: false, signIn: false, detail: NOT_FOUND['claude-code'] },
      { id: 'codex', ready: false, signIn: false, detail: NOT_FOUND.codex },
    ],
  );
  for (const id of ['claude-code', 'codex'] as const) {
    const events = await new Events(await postTurn(engine, turnBody({ runtime: id }))).rest();
    assert.deepEqual(events, [{ name: 'done', data: { ok: false, text: '', error: NOT_FOUND[id] } }]);
  }
  // Nothing was made for a runtime that isn't there: no Codex home written, no SDK fetched.
  assert.deepEqual(readdirSync(root), []);
});

test("a runtime whose folder Skalet didn't hand over can't run, and says so", async (t) => {
  const { env, sdk } = handedOver(t, { codex: true });
  const engine = await startEngine(
    t,
    localRuntimes(env, sdk, () => undefined),
  );
  const { runtimes } = (await (await fetch(`${engine.url}/runtimes`, { headers: AUTH })).json()) as {
    runtimes: { id: string; ready: boolean; detail?: string }[];
  };
  assert.deepEqual(runtimes[0], {
    ...runtimes[0],
    id: 'claude-code',
    ready: false,
    detail: "Skalet didn't hand Claude Code's folder to its engine.",
  });
  const events = await new Events(await postTurn(engine, turnBody())).rest();
  assert.deepEqual(events, [
    { name: 'done', data: { ok: false, text: '', error: "Skalet didn't hand Claude Code's folder to its engine." } },
  ]);
});

test('the agent is told where it is, each of the skalet tools, and to answer briefly with what it did', () => {
  for (const tool of ['apps', 'open_app', 'start_app', 'stop_app', 'restart_app', 'set_network', 'recent_activity'])
    assert.match(SYSTEM_PROMPT, new RegExp(`\\b${tool}\\b`));
  assert.match(SYSTEM_PROMPT, /\{app\}/);
  assert.match(SYSTEM_PROMPT, /\{on\}/);
  assert.match(SYSTEM_PROMPT, /Answer briefly, and say what you did\./);
  assert.ok(SYSTEM_PROMPT.length < 1000);
});

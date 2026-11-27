// The bundle Skalet embeds, internal/engine/dist/engine.mjs, as Skalet runs it: Node on the one file, in the environment
// Skalet gives it, with no harness found. It answers its health check without the token and nothing else without it,
// says each harness is missing, and ends when its stdin closes. It holds no Claude Agent SDK, only a stand-in and the
// pin the lockfile holds, and no Codex CLI.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { setTimeout as sleep } from 'node:timers/promises';
import { fileURLToPath } from 'node:url';
import { Events } from './support.ts';

const BUNDLE = fileURLToPath(new URL('../../internal/engine/dist/engine.mjs', import.meta.url));
const LOCKFILE = fileURLToPath(new URL('../pnpm-lock.yaml', import.meta.url));
/** Until the bundle is built (pnpm build here), there is none to test. */
const unbuilt = !existsSync(BUNDLE) && 'no internal/engine/dist/engine.mjs: pnpm build in engine/ first';

/** A port no one listens on now. */
async function freePort(): Promise<number> {
  const server = createServer();
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const address = server.address();
  await new Promise((resolve) => server.close(resolve));
  if (address === null || typeof address === 'string') throw new Error('No port.');
  return address.port;
}

test(
  'the bundle holds a stand-in for the Claude Agent SDK, the pin the lockfile holds for it, and neither SDK binary',
  { skip: unbuilt },
  () => {
    const bundle = readFileSync(BUNDLE, 'utf8');
    const lock =
      /\n {2}'@anthropic-ai\/claude-agent-sdk@(\d+\.\d+\.\d+)':\n {4}resolution: \{integrity: (sha512-[^}]+)\}/.exec(
        readFileSync(LOCKFILE, 'utf8'),
      );
    assert.ok(lock, 'engine/pnpm-lock.yaml holds the Claude Agent SDK');
    assert.ok(
      bundle.includes(`"${lock[1]}"`) && bundle.includes(`"${lock[2]}"`),
      'the bundle holds its version and hash',
    );
    assert.match(bundle, /Symbol\.for\(["']skalet\.claude-agent-sdk["']\)/);
    assert.doesNotMatch(bundle, /node_modules\/@anthropic-ai\/claude-agent-sdk\//);
    assert.doesNotMatch(bundle, /node_modules\/@openai\/codex\//);
    assert.match(bundle, /^\/\/ Skalet's engine, built from engine\//);
    assert.match(bundle, /The packages this bundle holds, and their licences\./);
  },
);

test('the bundle runs as Skalet runs it, and ends when Skalet closes its stdin', { skip: unbuilt }, async (t) => {
  const root = mkdtempSync(join(tmpdir(), 'skalet-engine-bundle-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const port = await freePort();
  const token = 'the-proxy-token-skalet-gave-the-bundle';
  // Only what Skalet gives a service: no SKALET_CLAUDE_PATH or SKALET_CODEX_PATH, so no harness is found or run.
  const env = {
    PATH: process.env.PATH ?? '',
    HOME: root,
    SKALET_LISTEN_MAIN: `127.0.0.1:${port}`,
    SKALET_PROXY_TOKEN: token,
    SKALET_APP_PRIVATE: join(root, 'private'),
    SKALET_APP_DATA: join(root, 'data'),
    SKALET_VERSION: '0.1.0',
    SKALET_EXIT_WITH_STDIN: '1',
    SKALET_OWNER_TOOLS_URL: 'http://127.0.0.1:9/api/owner/mcp',
    SKALET_OWNER_TOOLS_TOKEN: 'the-owner-tools-token',
    CLAUDE_CONFIG_DIR: join(root, 'harnesses', 'claude'),
    CODEX_HOME: join(root, 'harnesses', 'codex'),
  };
  const engine = spawn(process.execPath, [BUNDLE], { env, stdio: ['pipe', 'ignore', 'pipe'] });
  let said = '';
  engine.stderr.on('data', (chunk: Buffer) => {
    said += chunk.toString();
  });
  const ended = new Promise<number | null>((resolve) => engine.on('exit', resolve));
  t.after(() => engine.kill());
  const url = `http://127.0.0.1:${port}`;
  for (let tries = 0; ; tries++) {
    const health = await fetch(`${url}/health`).catch(() => null);
    if (health?.ok) {
      assert.deepEqual(await health.json(), { ok: true });
      break;
    }
    assert.ok(tries < 200, `the bundle didn't answer: ${said}`);
    await sleep(50);
  }
  assert.equal((await fetch(`${url}/harnesses`)).status, 403);
  const auth = { 'x-skalet-proxy': token };
  const { harnesses } = (await (await fetch(`${url}/harnesses`, { headers: auth })).json()) as {
    harnesses: { id: string; ready: boolean; detail?: string }[];
  };
  assert.deepEqual(
    harnesses.map(({ id, ready }) => ({ id, ready })),
    [
      { id: 'claude-code', ready: false },
      { id: 'codex', ready: false },
    ],
  );
  assert.match(harnesses[0]?.detail ?? '', /Claude Code isn't on this device/);
  const turn = await fetch(`${url}/turns`, {
    method: 'POST',
    headers: { ...auth, 'content-type': 'application/json' },
    body: JSON.stringify({ turn: 'bundle01', harness: 'codex', prompt: 'Hi' }),
  });
  const [done] = await new Events(turn).rest();
  assert.equal(done?.name, 'done');
  assert.match((done?.data as { error?: string } | undefined)?.error ?? '', /Codex wasn't found on this computer/);
  engine.stdin.end();
  assert.equal(await ended, 0, said);
  assert.match(said, /Skalet's engine 0\.1\.0 listens on 127\.0\.0\.1:/);
});

// What Skalet gives the engine, read and checked: where it listens, its proxy token, its private folder, the owner
// tools, and the harnesses' folders; and what is missing or wrong named, so the engine ends saying so.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readEnvironment } from '../src/environment.ts';

const GIVEN = {
  SKALET_LISTEN_MAIN: '127.0.0.1:53124',
  SKALET_PROXY_TOKEN: 'k3J9x0m2Q7vB1nZ8rT5yW4uE6iO0pA3sD9fG2hJ7kL1',
  SKALET_APP_PRIVATE: '/Users/kari/Library/Application Support/Skalet/apps/skalet-engine',
  SKALET_APP_DATA: '/Users/kari/.skalet/app-data/skalet-engine',
  SKALET_VERSION: '0.1.0',
  SKALET_EXIT_WITH_STDIN: '1',
  SKALET_OWNER_TOOLS_URL: 'http://127.0.0.1:4100/api/owner/mcp',
  SKALET_OWNER_TOOLS_TOKEN: 'owner-tools-token',
  CLAUDE_CONFIG_DIR: '/Users/kari/Library/Application Support/Skalet/harnesses/claude',
  CODEX_HOME: '/Users/kari/Library/Application Support/Skalet/harnesses/codex',
};

test('the environment Skalet gives the engine, as the engine reads it', () => {
  assert.deepEqual(readEnvironment(GIVEN), {
    host: '127.0.0.1',
    port: 53124,
    proxyToken: GIVEN.SKALET_PROXY_TOKEN,
    privateFolder: GIVEN.SKALET_APP_PRIVATE,
    version: '0.1.0',
    exitWithStdin: true,
    tools: { url: 'http://127.0.0.1:4100/api/owner/mcp', token: 'owner-tools-token' },
    claudeHome: GIVEN.CLAUDE_CONFIG_DIR,
    codexHome: GIVEN.CODEX_HOME,
  });
  const bare = readEnvironment({
    ...GIVEN,
    SKALET_LISTEN_MAIN: '[::1]:8080',
    SKALET_EXIT_WITH_STDIN: '',
    SKALET_VERSION: '',
  });
  assert.equal(bare.host, '::1');
  assert.equal(bare.port, 8080);
  assert.equal(bare.exitWithStdin, false);
  assert.equal(bare.version, '0.0.0');
});

test('a harness folder that is missing, or not absolute, is no folder: that harness is not handed over', () => {
  const env = readEnvironment({ ...GIVEN, CLAUDE_CONFIG_DIR: 'harnesses/claude', CODEX_HOME: undefined });
  assert.equal('claudeHome' in env, false);
  assert.equal('codexHome' in env, false);
});

test('what is missing or wrong is named', () => {
  const cases: [Record<string, string | undefined>, RegExp][] = [
    [{ SKALET_LISTEN_MAIN: undefined }, /SKALET_LISTEN_MAIN/],
    [{ SKALET_LISTEN_MAIN: '53124' }, /SKALET_LISTEN_MAIN is host:port/],
    [{ SKALET_LISTEN_MAIN: '127.0.0.1:' }, /SKALET_LISTEN_MAIN is host:port/],
    [{ SKALET_LISTEN_MAIN: '127.0.0.1:99999' }, /SKALET_LISTEN_MAIN is host:port/],
    [{ SKALET_LISTEN_MAIN: ':53124' }, /SKALET_LISTEN_MAIN is host:port/],
    [{ SKALET_PROXY_TOKEN: undefined }, /SKALET_PROXY_TOKEN/],
    [{ SKALET_PROXY_TOKEN: 'short' }, /SKALET_PROXY_TOKEN is shorter/],
    [{ SKALET_APP_PRIVATE: 'apps/skalet-engine' }, /SKALET_APP_PRIVATE is not an absolute path/],
    [{ SKALET_OWNER_TOOLS_URL: undefined }, /SKALET_OWNER_TOOLS_URL/],
    [{ SKALET_OWNER_TOOLS_URL: 'file:///etc/passwd' }, /SKALET_OWNER_TOOLS_URL is an http address/],
    [{ SKALET_OWNER_TOOLS_URL: 'not a url' }, /SKALET_OWNER_TOOLS_URL is an http address/],
    [{ SKALET_OWNER_TOOLS_TOKEN: '' }, /SKALET_OWNER_TOOLS_TOKEN/],
  ];
  for (const [changed, why] of cases) assert.throws(() => readEnvironment({ ...GIVEN, ...changed }), why);
});

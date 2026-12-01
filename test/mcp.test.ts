// Skalet's own MCP server (skalet mcp) against a real Skalet: an agent's MCP client, as a runtime would be, speaks to
// the command over its stdin and stdout, and through it installs, checks, stops, starts and removes an example app,
// reads the skills, and has a call with wrong arguments, or an endpoint with a key, refused before Skalet is asked.
import assert from 'node:assert/strict';
import { spawn, type ChildProcessWithoutNullStreams } from 'node:child_process';
import path from 'node:path';
import { createInterface } from 'node:readline';
import { after, before, test } from 'node:test';
import { startSkalet, type Skalet } from './support/skalet.ts';

const repo = path.resolve(import.meta.dirname, '..');
let skalet: Skalet;
let mcp: ChildProcessWithoutNullStreams;
const waiting = new Map<number, (message: Record<string, unknown>) => void>();
let next = 1;

before(async () => {
  skalet = await startSkalet();
  mcp = spawn(skalet.binary, ['mcp', '--data', skalet.data], { stdio: ['pipe', 'pipe', 'pipe'] });
  createInterface({ input: mcp.stdout }).on('line', (line) => {
    const message = JSON.parse(line) as { id?: number };
    if (typeof message.id === 'number') waiting.get(message.id)?.(message);
  });
});

after(async () => {
  mcp.stdin.end();
  await new Promise((resolve) => mcp.once('exit', resolve));
  await skalet.stop();
});

/** One request over the command's stdin, and its answer from its stdout. */
function request(method: string, params?: unknown): Promise<Record<string, unknown>> {
  const id = next++;
  return new Promise((resolve) => {
    waiting.set(id, resolve);
    mcp.stdin.write(JSON.stringify({ jsonrpc: '2.0', id, method, ...(params === undefined ? {} : { params }) }) + '\n');
  });
}

/** A tool call's text, parsed when it is JSON, and whether it is an error. */
async function tool(name: string, args: Record<string, unknown> = {}) {
  const answer = (await request('tools/call', { name, arguments: args })) as {
    result: { content: { text: string }[]; isError?: boolean };
  };
  const text = answer.result.content[0]?.text ?? '';
  let value: unknown = text;
  try {
    value = JSON.parse(text);
  } catch {
    // a failure's words, as they are
  }
  return { value: value as Record<string, unknown>, text, isError: answer.result.isError === true };
}

test('it introduces itself and lists its tools, each marked for what it changes', async () => {
  const hello = (await request('initialize', { protocolVersion: '2025-11-25', capabilities: {} })) as {
    result: { protocolVersion: string; serverInfo: { name: string } };
  };
  assert.equal(hello.result.protocolVersion, '2025-11-25');
  assert.equal(hello.result.serverInfo.name, 'skalet');
  mcp.stdin.write(JSON.stringify({ jsonrpc: '2.0', method: 'notifications/initialized' }) + '\n');
  const listed = (await request('tools/list')) as {
    result: { tools: { name: string; annotations: { readOnlyHint: boolean; destructiveHint: boolean } }[] };
  };
  const byName = new Map(listed.result.tools.map((t) => [t.name, t.annotations]));
  for (const name of ['skalet_info', 'apps', 'install_app', 'remove_app', 'runtimes', 'inference_endpoints'])
    assert.ok(byName.has(name), name);
  assert.equal(byName.get('apps')?.readOnlyHint, true);
  assert.equal(byName.get('remove_app')?.destructiveHint, true);
});

test('it tells what this Skalet is, and manages an app: install, list, stop, start, log, remove', async () => {
  const info = await tool('skalet_info');
  assert.equal(info.isError, false, info.text);
  assert.equal(info.value.launcher, skalet.launcher);
  const settings = info.value.settings as { name?: unknown; suggestions?: unknown };
  assert.equal(settings.name, info.value.name);
  assert.deepEqual(settings.suggestions, { skalet: true, off: [] });

  const installed = await tool('install_app', { source: path.join(repo, 'examples', 'service-hello') });
  assert.equal(installed.isError, false, installed.text);
  const listed = await tool('apps');
  const app = (listed.value.apps as { id: string; state: string }[]).find((a) => a.id === 'service-hello');
  assert.ok(app, listed.text);

  const stopped = await tool('stop_app', { id: 'service-hello' });
  assert.equal(stopped.value.state, 'stopped', stopped.text);
  const started = await tool('start_app', { id: 'service-hello' });
  assert.equal(started.isError, false, started.text);
  const log = await tool('app_logs', { id: 'service-hello', lines: 50 });
  assert.equal(log.isError, false, log.text);
  assert.equal(log.value.id, 'service-hello');

  const removed = await tool('remove_app', { id: 'service-hello', purge: true });
  assert.deepEqual(removed.value, { removed: 'service-hello', purged: true });
  const gone = await tool('apps');
  assert.ok(!(gone.value.apps as { id: string }[]).some((a) => a.id === 'service-hello'));
  const again = await tool('start_app', { id: 'service-hello' });
  assert.equal(again.isError, true, 'an app that is gone');
});

test("it reads the runtimes' state and the inference endpoints, and never takes a key", async () => {
  const runtimes = await tool('runtimes');
  assert.equal(runtimes.isError, false, runtimes.text);
  assert.ok(!runtimes.text.includes('"page"'), 'never a sign-in under way');
  assert.match(String(runtimes.value.signIn), /only in skalet\.app/);
  const endpoints = await tool('inference_endpoints');
  assert.deepEqual(endpoints.value, { endpoints: [] });
  const keyed = await tool('add_endpoint', { name: 'Gateway', url: 'https://gateway.example', key: 'sk-not-here' });
  assert.equal(keyed.isError, true);
  assert.ok(!keyed.text.includes('sk-not-here'));
});

test('wrong arguments are refused in its own words', async () => {
  const relative = await tool('install_app', { source: 'examples/static-hello' });
  assert.equal(relative.isError, true);
  assert.match(relative.text, /^The arguments of install_app aren't right/);
  const unknown = await tool('nope');
  assert.equal(unknown.isError, true);
});

test('it serves the skills to read', async () => {
  const listed = (await request('resources/list')) as { result: { resources: { uri: string }[] } };
  const uris = listed.result.resources.map((r) => r.uri);
  for (const skill of ['sdk', 'core', 'ui', 'spaces'])
    assert.ok(uris.includes(`skalet://skills/${skill}/SKILL.md`), skill);
  const read = (await request('resources/read', { uri: 'skalet://skills/core/SKILL.md' })) as {
    result: { contents: { text: string }[] };
  };
  assert.match(read.result.contents[0]?.text ?? '', /name: skalet-core/);
});

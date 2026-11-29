// What an app publishes, against a real Skalet: an example app with its own MCP server, a skill and a payload format,
// installed through Skalet's MCP server (skalet mcp). An agent finds the app's MCP address, reads the skill as a
// resource and the format at the app's front, and reaches the app's MCP server there itself: Skalet passes no app's
// tool on.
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

/** A tool call's JSON answer, failing the test when it is an error. */
async function tool(name: string, args: Record<string, unknown> = {}): Promise<Record<string, unknown>> {
  const answer = (await request('tools/call', { name, arguments: args })) as {
    result: { content: { text: string }[]; isError?: boolean };
  };
  const text = answer.result.content[0]?.text ?? '';
  assert.notEqual(answer.result.isError, true, text);
  return JSON.parse(text) as Record<string, unknown>;
}

type Published = {
  id: string;
  mcp: string | null;
  skills: { name: string; description: string; files: string[]; resources: string[] }[];
  formats: { name: string; path: string; urls: string[] }[];
};

test("an app's own MCP server, skill and payload format reach an agent through Skalet, each where it belongs", async () => {
  await tool('install_app', { source: path.join(repo, 'examples', 'mcp-hello') });
  const listed = (await tool('app_resources', { id: 'mcp-hello' })) as { apps: Published[] };
  const app = listed.apps[0];
  assert.ok(app?.mcp, JSON.stringify(listed));
  const front = new URL(app.mcp).origin;
  assert.equal(app.mcp, front + '/mcp');
  assert.deepEqual(
    app.skills.map((s) => [s.name, s.files]),
    [['notes', ['SKILL.md', 'payloads.md']]],
  );
  assert.deepEqual(app.formats, [
    { name: 'note', path: '/.skalet/spaces/formats/note.json', urls: [front + '/.skalet/spaces/formats/note.json'] },
  ]);

  const resources = (await request('resources/list')) as { result: { resources: { uri: string }[] } };
  const uris = resources.result.resources.map((r) => r.uri);
  assert.ok(uris.includes('skalet://apps/mcp-hello/skills/notes/SKILL.md'), uris.join(' '));
  assert.ok(uris.includes('skalet://skills/sdk/SKILL.md'), "Skalet's own skills beside it");
  const read = (await request('resources/read', { uri: 'skalet://apps/mcp-hello/skills/notes/payloads.md' })) as {
    result: { contents: { text: string }[] };
  };
  assert.match(read.result.contents[0]?.text ?? '', /^# A note's payload/);

  const format = await fetch(front + '/.skalet/spaces/formats/note.json');
  assert.equal(format.status, 200);
  assert.equal(format.headers.get('content-type'), 'application/json');
  assert.deepEqual(((await format.json()) as { required: string[] }).required, ['text']);
  assert.equal((await fetch(front + '/.skalet/spaces/formats/other.json')).status, 404);

  const known = (await (await fetch(front + '/.well-known/skalet')).json()) as { mcp?: string };
  assert.equal(known.mcp, app.mcp);
  // The agent reaches the app's own MCP server at its front, never through Skalet's.
  const hello = await fetch(app.mcp, {
    method: 'POST',
    headers: { 'content-type': 'application/json', origin: front },
    body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'initialize', params: { protocolVersion: '2025-11-25' } }),
  });
  assert.equal(
    ((await hello.json()) as { result: { serverInfo: { name: string } } }).result.serverInfo.name,
    'mcp-hello',
  );

  const removed = await tool('remove_app', { id: 'mcp-hello', purge: true });
  assert.deepEqual(removed, { removed: 'mcp-hello', purged: true });
});

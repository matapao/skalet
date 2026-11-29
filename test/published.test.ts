// What an app publishes, against a real Skalet: an example app that declares two tools, a skill and a payload format,
// installed through Skalet's MCP server (skalet mcp). An agent reads the skill as a resource and the format at the
// app's front; the app's tools reach it only once the owner turned them on, as <app>__<tool>, called by Skalet on the
// app's service as the owner's agent. No front passes a request to the tools on, and the app writes no MCP.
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

type ToolAnswer = { result: { content: { text: string }[]; isError?: boolean } };

/** A tool call's JSON answer, failing the test when it is an error. */
async function tool(name: string, args: Record<string, unknown> = {}): Promise<Record<string, unknown>> {
  const answer = (await request('tools/call', { name, arguments: args })) as ToolAnswer;
  const text = answer.result.content[0]?.text ?? '';
  assert.notEqual(answer.result.isError, true, text);
  return JSON.parse(text) as Record<string, unknown>;
}

/** A tool call that must fail, and what it says. */
async function refused(name: string, args: Record<string, unknown>): Promise<string> {
  const answer = (await request('tools/call', { name, arguments: args })) as ToolAnswer;
  assert.equal(answer.result.isError, true, name);
  return answer.result.content[0]?.text ?? '';
}

type Listed = { name: string; annotations?: { readOnlyHint?: boolean }; inputSchema: { required?: string[] } };

/** The tools Skalet's MCP server lists now, by name. */
async function listed(): Promise<Map<string, Listed>> {
  const answer = (await request('tools/list')) as { result: { tools: Listed[] } };
  return new Map(answer.result.tools.map((t) => [t.name, t]));
}

/** The owner turns the app's tools on or off for their agents, as skalet.app does, through the launcher's API. */
async function turn(on: boolean): Promise<number> {
  const response = await fetch(skalet.launcher + '/api/apps/tools-hello/tools', {
    method: 'POST',
    headers: { 'content-type': 'application/json', origin: skalet.launcher },
    body: JSON.stringify({ on }),
  });
  return response.status;
}

type Published = {
  id: string;
  toolsOn: boolean;
  tools: { name: string; annotations?: { readOnlyHint?: boolean } }[];
  skills: { name: string; files: string[] }[];
  formats: { name: string; path: string; urls: string[] }[];
};

test("an app's tools, skill and payload format reach an agent through Skalet, its tools once the owner turns them on", async () => {
  await tool('install_app', { source: path.join(repo, 'examples', 'tools-hello') });
  const app = ((await tool('app_resources', { id: 'tools-hello' })) as { apps: Published[] }).apps[0];
  assert.ok(app, 'the app published');
  assert.equal(app.toolsOn, false, 'off until the owner turns them on');
  assert.deepEqual(
    app.tools.map((t) => [t.name, t.annotations?.readOnlyHint === true]),
    [
      ['add_note', false],
      ['list_notes', true],
    ],
  );
  assert.deepEqual(
    app.skills.map((s) => [s.name, s.files]),
    [['notes', ['SKILL.md', 'payloads.md']]],
  );
  const front = new URL(app.formats[0]?.urls[0] ?? 'http://nowhere').origin;
  assert.deepEqual(app.formats, [
    { name: 'note', path: '/.skalet/spaces/formats/note.json', urls: [front + '/.skalet/spaces/formats/note.json'] },
  ]);

  const resources = (await request('resources/list')) as { result: { resources: { uri: string }[] } };
  const uris = resources.result.resources.map((r) => r.uri);
  assert.ok(uris.includes('skalet://apps/tools-hello/skills/notes/SKILL.md'), uris.join(' '));
  assert.ok(uris.includes('skalet://skills/sdk/SKILL.md'), "Skalet's own skills beside it");
  const read = (await request('resources/read', { uri: 'skalet://apps/tools-hello/skills/notes/payloads.md' })) as {
    result: { contents: { text: string }[] };
  };
  assert.match(read.result.contents[0]?.text ?? '', /^# A note's payload/);
  const format = await fetch(front + '/.skalet/spaces/formats/note.json');
  assert.equal(format.status, 200);
  assert.deepEqual(((await format.json()) as { required: string[] }).required, ['text']);

  // Off: no tool of the app is listed, and a call is refused before the app is reached.
  assert.equal((await listed()).has('tools-hello__add_note'), false);
  assert.match(await refused('tools-hello__add_note', { text: 'milk' }), /aren't on for your agents/);

  // On: both are listed with their own schemas and annotations, and called on the app's service as the owner's agent.
  assert.equal(await turn(true), 200);
  const tools = await listed();
  assert.equal(tools.get('tools-hello__list_notes')?.annotations?.readOnlyHint, true);
  assert.deepEqual(tools.get('tools-hello__add_note')?.inputSchema.required, ['text']);
  assert.deepEqual(await tool('tools-hello__add_note', { text: 'milk' }), { added: 1 });
  const notes = { notes: [{ text: 'milk', by: 'owner-agent' }] };
  assert.deepEqual(await tool('tools-hello__list_notes'), notes);
  assert.match(await refused('tools-hello__add_note', { text: '' }), /The input of add_note isn't right/);
  assert.deepEqual(await tool('tools-hello__list_notes'), notes, 'an input its schema refuses never reached the app');

  // No front passes a request to the tools on, whoever claims to be calling.
  const around = await fetch(front + '/.tools/add_note', {
    method: 'POST',
    headers: { 'content-type': 'application/json', origin: front, 'x-skalet-origin': 'owner-agent' },
    body: JSON.stringify({ text: 'sneaked' }),
  });
  assert.equal(around.status, 404);
  assert.deepEqual(await tool('tools-hello__list_notes'), notes);
  const known = (await (await fetch(front + '/.well-known/skalet')).json()) as Record<string, unknown>;
  assert.deepEqual(Object.keys(known).sort(), ['name', 'skalet']);

  assert.equal(await turn(false), 200);
  assert.equal((await listed()).has('tools-hello__list_notes'), false);
  const removed = await tool('remove_app', { id: 'tools-hello', purge: true });
  assert.deepEqual(removed, { removed: 'tools-hello', purged: true });
});

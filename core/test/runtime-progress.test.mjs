import assert from 'node:assert/strict';
import test from 'node:test';
import { realpathSync } from 'node:fs';
import path from 'node:path';
import fc from 'fast-check';
import { AgentRuntime } from '@skalet/core/runtime';
import { runtimeLimits } from '../dist/limits.js';
import { shownName, shownPath, stretches, withValues } from '../dist/runtime/progress.js';
import { codexHome, fakeClaude, fakeCodex, host, inFolder, spec } from './support-runtime.mjs';

// What a run says on its way, for both agents alike: each call by name as it starts, its end, the model at work between
// calls once for each stretch, a file it writes by its path in the folder as soon as its agent says which, and an item
// an agent's SDK doesn't name by its type, never dropped; every name and path within its length.

const allow = async () => ({ option: 'allow' });
/** The events a host renders a run's line from, in their order, each in short; a message as it streams, once. */
const line = (progress) =>
  progress
    .flatMap((p) => {
      if (p.type === 'tool') return [`tool ${p.call} ${p.summary}`];
      if (p.type === 'tool-done') return [`done ${p.call} ${p.ok}`];
      if (p.type === 'thinking') return ['thinking'];
      if (p.type === 'text') return ['text'];
      return [];
    })
    .filter((said, i, all) => said !== 'text' || all[i - 1] !== 'text');

test("Codex's run says each call as it starts and as it ends, its reasoning once a stretch, a file as it starts, and items its SDK doesn't name", () =>
  inFolder(async (dir) => {
    const progress = [];
    const result = await new AgentRuntime(
      fakeCodex(codexHome, { FAKE_CODEX_LOG: path.join(dir, 'codex.jsonl'), FAKE_CODEX_PROGRESS: '1' }),
      host,
    ).run(spec({ cwd: dir }), (p) => progress.push(p)).done;
    assert.equal(result.ok, true, result.error);
    const long = 'z'.repeat(runtimeLimits.toolNameChars);
    assert.deepEqual(line(progress), [
      // Its reasoning started, went on and ended: one stretch.
      'thinking',
      'tool c1 execute: ls -la game',
      // A command that exited 1 didn't do what it was asked.
      'done c1 false',
      // More reasoning after a call: another stretch.
      'thinking',
      // A file by its path in the folder, said as the edit starts, once, and ended once it completed.
      `tool f1:${path.join(dir, 'game', 'index.html')} edit ${path.join('game', 'index.html')}`,
      `done f1:${path.join(dir, 'game', 'index.html')} true`,
      // One outside the folder by its name alone, never where it is.
      `tool f2:${path.join(path.dirname(dir), 'elsewhere', 'secret.txt')} edit secret.txt`,
      `done f2:${path.join(path.dirname(dir), 'elsewhere', 'secret.txt')} false`,
      // Code mode's items, which the SDK doesn't name: by their type, or by the server and tool they call.
      'tool x1 code_mode_call',
      'tool x2 notes.read_page',
      'done x2 false',
      'done x1 true',
      // A type longer than any name, cut to its length.
      `tool x3 ${long}`,
      'tool m1 notes.save_page',
      'done m1 false',
      'tool s1 websearch "three.js cube"',
      'done s1 true',
      'text',
    ]);
    const tools = progress.filter((p) => p.type === 'tool');
    assert.deepEqual(
      tools.find((p) => p.call === 'x2').mcp,
      { server: 'notes', tool: 'read_page' },
      'a call to an MCP tool says its server and tool apart',
    );
    assert.equal(tools.find((p) => p.call === 'x3').tool, long);
    // A file it couldn't write outside its folder is a write refused, not a file changed.
    assert.deepEqual(
      progress.filter((p) => p.type === 'file').map((p) => p.file),
      [path.join(dir, 'game', 'index.html')],
    );
    assert.deepEqual(result.refusedWrites, [path.join(path.dirname(dir), 'elsewhere', 'secret.txt')]);
  }));

test("Codex's settings name no model where the run chose none: never an empty value", () =>
  inFolder(async (dir) => {
    const settings = async (model) => {
      const progress = [];
      await new AgentRuntime(fakeCodex(codexHome, { FAKE_CODEX_LOG: path.join(dir, 'codex.jsonl') }), host).run(
        spec({ cwd: dir, model, effort: 'high' }),
        (p) => progress.push(p),
      ).done;
      return progress.find((p) => p.type === 'settings').settings.map((s) => s.id);
    };
    assert.deepEqual(await settings(''), ['effort']);
    assert.deepEqual(await settings('fast'), ['model', 'effort']);
  }));

test("Claude Code's run says its thinking once a stretch, a write by its file before its input is whole, and each call's end", () =>
  inFolder(async (dir) => {
    const progress = [];
    const result = await new AgentRuntime(
      fakeClaude({ FAKE_CLAUDE_LOG: path.join(dir, 'agent.jsonl'), FAKE_CLAUDE_PROGRESS: '1' }),
      host,
    ).run(spec({ cwd: dir, ask: allow }), (p) => progress.push(p)).done;
    assert.equal(result.ok, true, result.error);
    assert.deepEqual(line(progress), [
      // Three parts of its thinking: one stretch.
      'thinking',
      // The write by its file as soon as its input names it: before the word after it, and before its message is whole.
      `tool wr1 Write ${path.join('game', 'index.html')}`,
      'text',
      'done wr1 true',
      // Thinking again after the call ended: a stretch of its own.
      'thinking',
      'text',
      'tool g1 Grep "TODO"',
      'done g1 true',
      'tool t1 Bash: npm test',
      'done t1 true',
      'text',
    ]);
    // Its settings carry a value each.
    for (const setting of progress.find((p) => p.type === 'settings').settings) assert.notEqual(setting.value, '');
    // The file it wrote as it gave it: in the folder's real path, as Claude Code started there.
    assert.deepEqual(
      progress.filter((p) => p.type === 'file').map((p) => p.file),
      [path.join(realpathSync(dir), 'game', 'index.html')],
    );
  }));

test("a helper's call and its own end as calls do too, besides helper-done, and a write refused outside the folder ends not done", () =>
  inFolder(async (dir) => {
    const outside = path.join(path.dirname(dir), 'elsewhere.md');
    const progress = [];
    await new AgentRuntime(
      fakeClaude({ FAKE_CLAUDE_LOG: path.join(dir, 'agent.jsonl'), FAKE_CLAUDE_HELPER: outside }),
      host,
    ).run(spec({ cwd: dir, ask: allow }), (p) => progress.push(p)).done;
    const ends = progress.filter((p) => p.type === 'tool-done');
    assert.deepEqual(
      ends.find((p) => p.call === 'h1'),
      { type: 'tool-done', call: 'h1', ok: true },
    );
    assert.deepEqual(
      ends.find((p) => p.call === 'w1'),
      { type: 'tool-done', call: 'w1', ok: false },
    );
    // A write outside its folder shows by the file's name alone.
    assert.equal(progress.find((p) => p.type === 'tool' && p.call === 'w1').summary, 'Write elsewhere.md');
  }));

test('a path as shown is in the folder, from there, or a name alone, never where outside it is, within its length', () => {
  const folder = path.resolve('/work/run');
  assert.equal(shownPath(path.join(folder, 'game', 'index.html'), folder), path.join('game', 'index.html'));
  assert.equal(shownPath('notes.md', folder), 'notes.md');
  assert.equal(shownPath('/etc/passwd', folder), 'passwd');
  assert.equal(shownPath('../../home/ada/.ssh/id', folder), 'id');
  fc.assert(
    fc.property(fc.array(fc.string({ minLength: 1, maxLength: 40 }), { minLength: 1, maxLength: 12 }), (parts) => {
      const shown = shownPath(path.join(...parts), folder);
      assert.ok(shown.length <= runtimeLimits.shownPathChars);
      assert.ok(!path.isAbsolute(shown), shown);
      assert.ok(!shown.split(path.sep).includes('..'), shown);
      assert.ok(!/[\p{Cc}\p{Cf}]/u.test(shown), JSON.stringify(shown));
    }),
  );
});

test('a name as shown is on one line, within its length; settings without a value are left out', () => {
  assert.equal(shownName('read\npage\u202e'), 'readpage');
  assert.equal(shownName('x'.repeat(1000)).length, runtimeLimits.toolNameChars);
  assert.deepEqual(
    withValues([
      { id: 'model', name: 'Model', value: '' },
      { id: 'effort', name: 'Effort', value: 'high' },
    ]).map((s) => s.id),
    ['effort'],
  );
});

test('thinking is said once a stretch: until anything else is said', () => {
  const said = [];
  const out = stretches((p) => said.push(p.type));
  out.think();
  out.think();
  out.say({ type: 'text', text: 'a' });
  out.think();
  out.say({ type: 'tool-done', call: 'c', ok: true });
  out.say({ type: 'tool-done', call: 'd', ok: true });
  out.think();
  assert.deepEqual(said, ['thinking', 'text', 'thinking', 'tool-done', 'tool-done', 'thinking']);
});

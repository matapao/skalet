// A checkpoint or a snapshot an earlier version kept may hold what this one no longer has: the person's drafts of the
// mails drafted for them. Each is taken without them, its views drawn as they were. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { memoryResults, startUi, type Shown, type ViewCheckpoint, type ViewSnapshot } from '../src/index.js';
import { mcpClient } from './helpers.js';

/** A draft as 0.1 kept it: the mail by its digest, and how far its send went. */
const OLD_DRAFTS = [{ view: 'note', panel: 'p', id: 'd1', of: 'a'.repeat(64), state: 'draft' }];

test('a checkpoint and a snapshot an earlier version kept with drafts are taken without them', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'earlier-checkpoints-'));
  const uiKit = await startUi({ waitMs: 300 });
  const ui = uiKit.open({ results: memoryResults(dir), dir });
  const { mcp, json } = await mcpClient(ui.url);
  try {
    await json('show_view', { name: 'note', title: 'Note', panels: [{ id: 'p', card: 'text', text: 'Call Kari.' }] });
    const saved = { ...JSON.parse(JSON.stringify(ui.checkpoint())), drafts: OLD_DRAFTS } as ViewCheckpoint;
    const shown: Shown[] = [];
    const restored = uiKit.open({ results: memoryResults() }, { onView: (v) => shown.push(v) });
    try {
      assert.deepEqual(await restored.restore(saved), [], 'no view is refused');
      assert.ok(shown.some((v) => v.name === 'note'));
      assert.equal('drafts' in restored.checkpoint(), false, 'and it keeps none');
    } finally {
      restored.close();
    }
    const snap = { ...ui.snapshot(), drafts: OLD_DRAFTS } as ViewSnapshot;
    const started: Shown[] = [];
    const next = uiKit.open({ results: memoryResults() }, { onView: (v) => started.push(v) });
    try {
      await next.startFrom(snap, {});
      assert.ok(started.some((v) => v.name === 'note'));
      assert.equal('drafts' in next.snapshot(), false);
    } finally {
      next.close();
    }
  } finally {
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
});

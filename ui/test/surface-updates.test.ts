// A host that takes the window's views as a stream (onSurface): each view made once and then sent as what changed, a
// sort as data, an ask's surfaces deleted once it is answered, every view whole again for a window that opens late or
// misses an update, and all of them deleted when the task closes. Replayed in order, the stream is valid A2UI to a stock
// processor that validates strictly, and leaves it holding what the window shows. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { startUi, memoryResults, stateOf, type ViewUpdate } from '../src/index.js';
import { applyMessages, sameJson, type SurfaceState } from '../src/surface-stream.js';
import { mcpClient, sleep } from './helpers.js';
import { byId, heldOf, stockProcessor } from './stock-a2ui.js';

const until = async (f: () => boolean, ms = 8000) => {
  const end = Date.now() + ms;
  while (!f()) {
    if (Date.now() > end) throw new Error('timed out');
    await sleep(20);
  }
};
const kinds = (messages: Record<string, unknown>[]) => messages.map((m) => Object.keys(m).find((k) => k !== 'version'));
const surfaceIdsOf = (u: ViewUpdate) => [
  ...new Set(
    [...u.wide, ...u.compact].map(
      (m) => (Object.values(m).find((v) => v && typeof v === 'object') as { surfaceId: string }).surfaceId,
    ),
  ),
];

test('a view, sorted, an ask answered, a resync and the task closed, as onSurface sends them: valid A2UI, and what the window shows', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'surface-updates-'));
  const results = memoryResults(dir);
  const invoices = results.add({
    server: 'accounts',
    tool: 'list_invoices',
    value: [
      { number: 'INV-2026-0412', customer: 'Havgap Media', amount: 31050 },
      { number: 'INV-2026-0418', customer: 'Brattli Verksted', amount: 19800 },
    ],
  }).id;
  const uiKit = await startUi({ waitMs: 300 });
  const updates: ViewUpdate[] = [];
  const ui = uiKit.open({ results, dir }, { onSurface: (u) => updates.push(structuredClone(u)) });
  const { mcp, json } = await mcpClient(ui.url);
  let closed = false;
  try {
    await json('show_view', { name: 'inv', title: 'Invoices', panels: [{ id: 't', card: 'table', from: invoices }] });
    const made = updates.filter((u) => u.view === 'inv');
    assert.equal(made.length, 1);
    assert.deepEqual(
      [made[0].rev, kinds(made[0].wide), kinds(made[0].compact)],
      [
        1,
        ['createSurface', 'updateComponents', 'updateDataModel'],
        ['createSurface', 'updateComponents', 'updateDataModel'],
      ],
    );
    assert.deepEqual(surfaceIdsOf(made[0]), ['inv', 'inv~compact'], "each of a view's surfaces under an id of its own");
    assert.equal(typeof made[0].seq, 'number');
    assert.ok(made[0].probes?.wide.length, 'what to read back, as a showing has it');

    assert.equal(
      ui.event({ type: 'view', view: 'inv', action: 'sort', panel: 't', field: 'amount', dir: 'asc' }),
      true,
    );
    await until(() => updates.filter((u) => u.view === 'inv').length === 2);
    const sorted = updates.filter((u) => u.view === 'inv')[1];
    assert.equal(sorted.rev, 2);
    assert.ok(
      !kinds(sorted.wide).includes('createSurface') && kinds(sorted.wide).includes('updateDataModel'),
      `a sort is data: ${kinds(sorted.wide).join(', ')}`,
    );

    // an ask, in its own pane, answered: its surfaces are deleted
    const answer = ui.ask(
      {
        message: 'Send the reminder?',
        schema: { type: 'object', properties: { note: { type: 'string', title: 'Note' } } },
      },
      new AbortController().signal,
    );
    await until(() => updates.some((u) => u.ask));
    const asked = updates.find((u) => u.ask)!;
    ui.event({
      type: 'action',
      view: asked.view,
      name: 'answer',
      context: { ticket: asked.ask!.ticket, 'f:note': 'Before Friday' },
    });
    assert.deepEqual(await answer, { action: 'accept', content: { note: 'Before Friday' } });
    await until(() => updates.some((u) => u.view === asked.view && u.gone));
    const gone = updates.find((u) => u.view === asked.view && u.gone)!;
    assert.deepEqual([kinds(gone.wide), kinds(gone.compact)], [['deleteSurface'], ['deleteSurface']]);

    // a window that opens late gets every view whole; one that missed an update asks for it again
    const late = ui.surfaces();
    assert.deepEqual(
      late.map((u) => [u.view, u.reset, kinds(u.wide)[0]]),
      [['inv', true, 'createSurface']],
    );
    assert.deepEqual(
      byId(stateOf(late[0].wide)),
      byId(applyMessages(applyMessages(undefined, made[0].wide), sorted.wide)),
      'whole, as the stream made it',
    );
    const before = updates.length;
    assert.equal(ui.event({ type: 'resync', view: 'inv' }), true);
    assert.equal(ui.event({ type: 'resync', view: 'nothing-here' }), false);
    assert.deepEqual(
      updates.slice(before).map((u) => [u.view, u.reset]),
      [['inv', true]],
    );

    ui.close();
    closed = true;
    assert.deepEqual(
      updates
        .filter((u) => u.gone)
        .map((u) => u.view)
        .sort(),
      [asked.view, 'inv'].sort(),
      'the task closed: none is left',
    );

    // replayed in order to a stock processor, as a window would: a reset drops what it holds of the view first
    const names = updates
      .flatMap((u) => [...u.wide, ...u.compact])
      .flatMap((m) =>
        ((m.updateComponents as { components?: { component: string }[] } | undefined)?.components ?? []).map(
          (c) => c.component,
        ),
      );
    const processor = stockProcessor(names);
    const held = new Map<string, SurfaceState | undefined>();
    for (const u of updates) {
      for (const [id, messages] of [
        [u.view, u.wide],
        [`${u.view}~compact`, u.compact],
      ] as const) {
        if (u.reset && processor.model.getSurface(id)) processor.model.deleteSurface(id);
        processor.processMessages(messages); // throws on anything strict A2UI refuses
        held.set(id, applyMessages(u.reset ? undefined : held.get(id), messages, id));
        const there = heldOf(processor, id),
          mine = held.get(id);
        assert.equal(!!there, !!mine, `${id} at ${u.view}#${u.rev}: held by both or neither`);
        if (there && mine)
          assert.ok(sameJson(there.data, mine.data ?? {}), `${id} at ${u.view}#${u.rev}: the same data`);
      }
    }
    assert.equal([...held.values()].filter(Boolean).length, 0, 'nothing held once the task closed');
  } finally {
    await mcp.close();
    if (!closed) ui.close();
    await uiKit.close();
  }
});

test('a host that takes no stream is sent none, and keeps none', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'surface-updates-none-'));
  const results = memoryResults(dir);
  const uiKit = await startUi({ waitMs: 300 });
  const ui = uiKit.open({ results, dir }, {});
  const { mcp, json } = await mcpClient(ui.url);
  try {
    await json('show_view', {
      name: 'note',
      title: 'Note',
      panels: [{ id: 'n', card: 'text', text: 'Two are overdue.' }],
    });
    assert.deepEqual(ui.surfaces(), []);
    assert.equal(ui.event({ type: 'resync' }), false);
  } finally {
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
});

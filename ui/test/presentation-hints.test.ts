// A host that draws views itself (onPresentation) gets what the UI's own surface offers: the suggestions, by whom, the
// hooks and their switches, a view's steps, and how to sort, pick and compute again; each hint is the action the UI's
// own button sends, and does what it does. Templates a host registers at start are checked then, listed, started by
// name, and a slot's suggestions are shown as the template's. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { startUi, memoryResults, type Shown, type ViewPresentation } from '../src/index.js';
import { componentIn, mcpClient, sleep, type SurfaceComponent } from './helpers.js';

const until = async (f: () => boolean, ms = 8000) => {
  const end = Date.now() + ms;
  while (!f()) {
    if (Date.now() > end) throw new Error('timed out');
    await sleep(20);
  }
};
const send = (hint: { event: string; context: Record<string, unknown> }, view: string) => ({
  type: 'action',
  view,
  name: hint.event,
  context: hint.context,
});

test("a host that draws views itself is offered what the surface offers, and each hint does what the surface's button does", async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'presentation-hints-'));
  const results = memoryResults(dir);
  const invoices = results.add({
    server: 'accounts',
    tool: 'list_invoices',
    value: [
      { number: 'INV-2026-0412', customer: 'Havgap Media', amount: 31050 },
      { number: 'INV-2026-0418', customer: 'Brattli Verksted', amount: 19800 },
    ],
  }).id;
  const uiKit = await startUi({ waitMs: 300, jobs: { perDay: 3 } });
  const shown: Shown[] = [],
    presented = new Map<string, ViewPresentation>(),
    suggested: string[] = [];
  const ui = uiKit.open(
    { results, dir },
    {
      onView: (v) => shown.push(v),
      onPresentation: (v) => presented.set(v.name, v),
      onSuggest: (p) => {
        suggested.push(p);
      },
      onJob: async () => ({ id: 'job-1' }),
    },
  );
  const { mcp, json } = await mcpClient(ui.url);
  try {
    await json('show_view', {
      name: 'review',
      title: 'Review',
      panels: [
        { id: 'inv', card: 'table', from: invoices, title: 'Invoices' },
        { id: 'one', card: 'record', title: 'Invoice', detail: { of: 'inv' } },
        {
          id: 'total',
          card: 'kpi',
          from: invoices,
          title: 'Next year',
          value: 'sum(amount) * (1 + $growth)',
          inputs: { growth: { value: 0.04, label: 'Growth' } },
        },
      ],
      suggestions: [{ label: 'Who first?', prompt: 'Who should be chased first?' }],
      hooks: [
        {
          label: 'Chase',
          when: { picked: 'inv' },
          do: { job: { prompt: 'Draft a reminder for the invoice picked.' } },
        },
      ],
    });
    const v = presented.get('review')!,
      panel = (id: string) => presented.get('review')!.panels.find((p) => p.id === id)!;
    assert.deepEqual(v.suggestions, [
      {
        label: 'Who first?',
        by: 'model',
        take: { event: 'suggest', context: { n: 0, label: 'Who first?', prompt: 'Who should be chased first?' } },
      },
    ]);
    const button = componentIn<SurfaceComponent & { action: { event: unknown } }>(
      shown.at(-1)!.wide,
      (c) => c.id === 'suggest_0',
    );
    assert.deepEqual(
      button.action.event,
      { name: v.suggestions[0].take.event, context: v.suggestions[0].take.context },
      "the same action as the surface's button",
    );
    assert.deepEqual([v.hooks![0].state, v.hooks![0].switch], ['off', { event: 'hook', context: { n: 0, on: true } }]);
    assert.match(v.hooks![0].does, /pick/i);
    assert.deepEqual(panel('inv').sorts?.amount, {
      event: 'view_action',
      context: { action: 'sort', panel: 'inv', field: 'amount' },
    });
    assert.equal(panel('inv').picks, true);
    assert.deepEqual(panel('total').recompute, { event: 'set_inputs', context: { panel: 'total' } });
    // each does what the surface's button does
    assert.equal(ui.event(send(panel('inv').sorts!.amount, 'review')), true);
    await until(() => panel('inv').sort === 'amount asc');
    assert.equal(ui.event(send(v.suggestions[0].take, 'review')), true);
    assert.deepEqual(suggested, ['Who should be chased first?']);
    assert.equal(ui.event(send(v.hooks![0].switch!, 'review')), true);
    await until(() => presented.get('review')!.hooks![0].state === 'on');
    const before = panel('total').value;
    assert.equal(
      ui.event(
        send(
          { ...panel('total').recompute!, context: { ...panel('total').recompute!.context, 'in:growth': '0,1' } },
          'review',
        ),
      ),
      true,
    );
    await until(() => panel('total').value !== before);
    // a view shown a step at a time: the way on, and back
    await json('show_view', {
      name: 'steps',
      title: 'Steps',
      steps: true,
      panels: [
        { id: 'a', card: 'text', text: 'First.' },
        { id: 'b', card: 'text', text: 'Second.' },
      ],
    });
    assert.deepEqual(presented.get('steps')!.step, { at: 1, of: 2, next: { event: 'step', context: { to: 2 } } });
    assert.equal(ui.event(send(presented.get('steps')!.step!.next!, 'steps')), true);
    await until(() => presented.get('steps')!.step?.at === 2);
    assert.deepEqual(presented.get('steps')!.step!.back, { event: 'step', context: { to: 1 } });
  } finally {
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
});

test("templates a host registers at start: one that does not fit stops the start; listed; started by name; a slot's suggestions are the template's", async () => {
  const review = {
    name: 'Review',
    about: 'A note to review',
    slots: {
      note: { title: 'Note', block: 'text', suggestions: [{ label: 'Summarise', prompt: 'Summarise the note.' }] },
    },
  };
  await assert.rejects(
    startUi({ templates: [{ name: 'Broken', slots: { a: { title: 'A', block: 'gauge' } } }] }),
    /templates: Broken does not fit/,
  );
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'presentation-templates-'));
  const uiKit = await startUi({ waitMs: 300, templates: [review] });
  const presented = new Map<string, ViewPresentation>();
  const ui = uiKit.open({ results: memoryResults(dir), dir }, { onPresentation: (v) => presented.set(v.name, v) });
  const { mcp, json } = await mcpClient(ui.url);
  try {
    assert.deepEqual(uiKit.templates(), [{ name: 'Review', about: 'A note to review' }]);
    assert.deepEqual(await ui.useTemplate('Missing'), {
      started: false,
      problems: ['No template is named "Missing"; registered: Review.'],
    });
    assert.equal((await ui.useTemplate('Review')).started, true);
    await json('show_view', {
      slot: 'note',
      panels: [{ card: 'text', text: 'Two invoices are overdue.' }],
      suggestions: [{ label: 'Mine', prompt: "The model's own, which a template's slot leaves out." }],
    });
    const view = [...presented.values()].find((p) => p.title === 'Note')!;
    assert.deepEqual(
      view.suggestions?.map((s) => [s.label, s.by]),
      [['Summarise', 'template']],
    );
  } finally {
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
});

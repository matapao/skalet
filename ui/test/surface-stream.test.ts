// A view as a stream of A2UI messages: each showing sends only what changed (the components that changed, the data at
// the places that changed), and a stock A2UI processor, validating strictly, makes from that stream exactly the surface
// of the last showing. A surface that drops a component is made again, since A2UI deletes no component. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import fc from 'fast-check';
import { startUi, memoryResults, type Shown } from '../src/index.js';
import {
  applyMessages,
  dataWrites,
  renamed,
  sameJson,
  stateOf,
  surfaceDelta,
  type SurfaceState,
} from '../src/surface-stream.js';
import { UI_CATALOG } from '../src/catalog-id.js';
import { mcpClient } from './helpers.js';
import { byId, heldOf, stockProcessor } from './stock-a2ui.js';

function state(s: SurfaceState | undefined): SurfaceState {
  assert.ok(s, 'a state');
  return s;
}

test('a data model changes by writes at the deepest places that changed: a list that grows by its new rows, a key gone by no value', () => {
  const rows = [
    { name: 'Havgap Media', amount: 31050 },
    { name: 'Brattli Verksted', amount: 19800 },
  ];
  assert.deepEqual(
    dataWrites(
      { panels: { p: { rows } } },
      { panels: { p: { rows: [...rows, { name: 'Fjord Bakeri', amount: 4200 }] } } },
    ),
    [{ path: '/panels/p/rows/2', value: { name: 'Fjord Bakeri', amount: 4200 } }],
  );
  assert.deepEqual(dataWrites({ panels: { p: { rows, sort: 'name' } } }, { panels: { p: { rows } } }), [
    { path: '/panels/p/sort' },
  ]);
  assert.deepEqual(dataWrites({ a: { b: 1 } }, { a: { b: 2 } }), [{ path: '/a/b', value: 2 }]);
  // what A2UI cannot write at its place is written with what holds it: null removes there, and a list keeps its length
  assert.deepEqual(dataWrites({ a: { b: 1, c: 2 } }, { a: { b: null, c: 2 } }), [
    { path: '/a', value: { b: null, c: 2 } },
  ]);
  assert.deepEqual(dataWrites({ a: { list: [1, 2, 3] } }, { a: { list: [1, 2] } }), [
    { path: '/a/list', value: [1, 2] },
  ]);
  // keys are JSON Pointer steps, escaped
  assert.deepEqual(dataWrites({ 'a/b': { '~': 1 } }, { 'a/b': { '~': 2 } }), [{ path: '/a~1b/~0', value: 2 }]);
  // many changes below one place are one write of all of it
  const many = Object.fromEntries(Array.from({ length: 80 }, (_, i) => [`k${i}`, i]));
  assert.deepEqual(dataWrites({ m: {} }, { m: many }), [{ path: '/m', value: many }]);
  assert.deepEqual(dataWrites({ a: 1 }, { a: 1 }), []);
});

test('applying the writes of a change to the model before gives the model after, for any two models', () => {
  const json = fc.letrec((tie) => ({
    value: fc.oneof(
      { depthSize: 'small' },
      fc.integer(),
      fc.string({ maxLength: 4 }),
      fc.boolean(),
      fc.constant(null),
      tie('list'),
      tie('record'),
    ),
    list: fc.array(tie('value'), { maxLength: 4 }),
    record: fc.dictionary(fc.constantFrom('a', 'b', 'c/d', '~e', '0'), tie('value'), { maxKeys: 4 }),
  }));
  const model = json.record;
  fc.assert(
    fc.property(model, model, (before, next) => {
      const at = {
        surfaceId: 's',
        catalogId: UI_CATALOG,
        components: [{ id: 'root', component: 'Column', children: [] }],
      };
      const after = applyMessages(
        { ...at, data: before },
        surfaceDelta({ ...at, data: before }, { ...at, data: next }),
      );
      return sameJson(after?.data ?? {}, next);
    }),
    { numRuns: 500 },
  );
});

test('a surface that drops a component, or changes its catalog, is deleted and made again; one that changes nothing sends nothing', () => {
  const at: SurfaceState = {
    surfaceId: 'v',
    catalogId: UI_CATALOG,
    components: [
      { id: 'root', component: 'Column', children: ['a', 'b'] },
      { id: 'a', component: 'Text', text: 'A' },
      { id: 'b', component: 'Text', text: 'B' },
    ],
  };
  assert.deepEqual(surfaceDelta(at, structuredClone(at)), []);
  const changed = surfaceDelta(at, {
    ...at,
    components: at.components.map((c) => (c.id === 'b' ? { ...c, text: 'B2' } : c)),
  });
  assert.deepEqual(changed, [
    { version: 'v0.9', updateComponents: { surfaceId: 'v', components: [{ id: 'b', component: 'Text', text: 'B2' }] } },
  ]);
  const dropped = surfaceDelta(at, {
    ...at,
    components: [{ id: 'root', component: 'Column', children: ['a'] }, at.components[1]],
  });
  assert.deepEqual(
    dropped.map((m) => Object.keys(m).find((k) => k !== 'version')),
    ['deleteSurface', 'createSurface', 'updateComponents'],
  );
  assert.equal(surfaceDelta(at, { ...at, catalogId: 'other' })[0].deleteSurface !== undefined, true);
});

test('a view shown, sorted, grown, given a panel and losing it, as a stream: a stock processor validating strictly makes each showing exactly', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'surface-stream-'));
  const results = memoryResults(dir);
  const customers = results.add({
    server: 'crm',
    tool: 'list_customers',
    value: [
      { customer: 'Havgap Media', city: 'Bergen', amount: 31050 },
      { customer: 'Brattli Verksted', city: 'Voss', amount: 19800 },
    ],
  }).id;
  const more = results.add({
    server: 'crm',
    tool: 'list_customers',
    value: [
      { customer: 'Havgap Media', city: 'Bergen', amount: 31050 },
      { customer: 'Brattli Verksted', city: 'Voss', amount: 19800 },
      { customer: 'Fjord Bakeri', city: 'Odda', amount: 4200 },
    ],
  }).id;
  const uiKit = await startUi({ waitMs: 300 });
  const shown: Shown[] = [];
  const ui = uiKit.open({ results, dir }, { onView: (v) => shown.push(v) });
  const { mcp, json } = await mcpClient(ui.url);
  try {
    const table = { id: 'cust', card: 'table', from: customers, title: 'Customers' };
    await json('show_view', { name: 'crm', title: 'Customers', panels: [table] });
    await json('act_in_view', { view: 'crm', action: 'sort', panel: 'cust', field: 'amount', dir: 'asc' });
    await json('show_view', { name: 'crm', title: 'Customers', panels: [{ ...table, from: more }] });
    await json('show_view', {
      name: 'crm',
      title: 'Customers',
      panels: [
        { ...table, from: more },
        { id: 'n', card: 'kpi', from: more, value: 'sum(amount)', title: 'Total' },
      ],
      suggestions: [{ label: 'Who owes most?', prompt: 'Who owes most?' }],
    });
    await json('show_view', { name: 'crm', title: 'Customers', panels: [{ ...table, from: more }] });
    const showings = shown.filter((v) => v.name === 'crm');
    assert.ok(showings.length >= 5, `${showings.length} showings`);
    for (const which of ['wide', 'compact'] as const) {
      const id = which === 'wide' ? 'crm' : 'crm~compact';
      const states = showings.map((v) => renamed(state(stateOf(v[which])), id));
      const processor = stockProcessor(states.flatMap((s) => s.components.map((c) => String(c.component))));
      let before: SurfaceState | undefined,
        sent = 0,
        whole = 0;
      const kinds: string[][] = [];
      for (const next of states) {
        const messages = surfaceDelta(before, next);
        kinds.push(messages.map((m) => Object.keys(m).find((k) => k !== 'version')!));
        sent += JSON.stringify(messages).length;
        whole += JSON.stringify(next).length;
        processor.processMessages(messages); // throws on anything strict A2UI refuses
        const held = heldOf(processor, id)!;
        assert.deepEqual(
          held.components,
          Object.fromEntries(next.components.map((c) => [c.id, c])),
          `${which}: the components of the showing`,
        );
        assert.ok(sameJson(held.data, next.data ?? {}), `${which}: the data of the showing`);
        assert.deepEqual(
          byId(applyMessages(before, messages, id)),
          byId(next),
          `${which}: a window's own state follows the stream (${kinds.length})`,
        );
        before = next;
      }
      assert.deepEqual(kinds[0], ['createSurface', 'updateComponents', 'updateDataModel'], `${which}: made once`);
      assert.ok(
        !kinds[1].includes('createSurface') && kinds[1].includes('updateDataModel'),
        `${which}: a sort sends data, not a new surface: ${kinds[1].join(', ')}`,
      );
      assert.ok(!kinds[2].includes('createSurface'), `${which}: a row more is data: ${kinds[2].join(', ')}`);
      assert.ok(
        !kinds[3].includes('createSurface'),
        `${which}: a panel added is components added: ${kinds[3].join(', ')}`,
      );
      assert.equal(kinds[4][0], 'deleteSurface', `${which}: a panel gone makes the surface again`);
      assert.ok(sent < whole, `${which}: the stream is smaller than the showings: ${sent} of ${whole}`);
    }
  } finally {
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
});

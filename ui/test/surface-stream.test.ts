// A surface as a stream of A2UI messages: each change sends only what changed (the components that changed, the data at
// the places that changed), and a stock A2UI processor, validating strictly, makes from that stream exactly the surface
// of the last state. A surface that drops a component is made again, since A2UI deletes no component. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fc from 'fast-check';
import {
  applyMessages,
  dataWrites,
  messagesOf,
  sameJson,
  stateOf,
  surfaceDelta,
  surfaceIdOf,
  surfacesAfter,
  pointerOf,
  type SurfaceState,
  unsafePath,
} from '../src/surface-stream.js';
import { MAX_LIST_ITEMS } from '../src/surface-limits.js';
import { BASIC_CATALOG, surfaceOf } from '../src/catalog-id.js';
import { checkMessages } from '../src/a2ui-check.js';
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
    record: fc.dictionary(fc.constantFrom('a', 'b', 'c/d', '~e', '0', '', 'constructor'), tie('value'), { maxKeys: 4 }),
  }));
  const model = json.record;
  fc.assert(
    fc.property(model, model, (before, next) => {
      const at = {
        surfaceId: 's',
        catalogId: BASIC_CATALOG,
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
    catalogId: BASIC_CATALOG,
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

test('a list of customers made, sorted, grown, given a total and losing it, as a stream: a stock processor validating strictly makes each state exactly', () => {
  const rows = [
    { customer: 'Havgap Media', city: 'Bergen', amount: 31050 },
    { customer: 'Brattli Verksted', city: 'Voss', amount: 19800 },
  ];
  const list = [
    { id: 'root', component: 'Column', children: ['title', 'rows'] },
    { id: 'title', component: 'Text', text: 'Customers', variant: 'h2' },
    { id: 'rows', component: 'List', children: { componentId: 'row', path: '/rows' } },
    { id: 'row', component: 'Text', text: { path: 'customer' } },
  ];
  const withTotal = [
    { id: 'root', component: 'Column', children: ['title', 'rows', 'total'] },
    ...list.slice(1),
    { id: 'total', component: 'Text', text: { path: '/total' } },
  ];
  const at = (components: Record<string, unknown>[], data: Record<string, unknown>): SurfaceState =>
    state(stateOf(surfaceOf('crm', BASIC_CATALOG, components, data)));
  const sorted = [...rows].sort((a, b) => a.amount - b.amount);
  const grown = [...sorted, { customer: 'Fjord Bakeri', city: 'Odda', amount: 4200 }];
  const states = [
    at(list, { rows }),
    at(list, { rows: sorted }),
    at(list, { rows: grown }),
    at(withTotal, { rows: grown, total: '55 050' }),
    at(list, { rows: grown }),
  ];
  const processor = stockProcessor([]);
  let before: SurfaceState | undefined,
    sent = 0,
    whole = 0;
  const kinds: string[][] = [];
  for (const next of states) {
    const messages = surfaceDelta(before, next);
    kinds.push(messages.map((m) => Object.keys(m).find((k) => k !== 'version')!));
    sent += JSON.stringify(messages).length;
    whole += JSON.stringify(messagesOf(next)).length;
    processor.processMessages(structuredClone(messages) as never); // throws on anything strict A2UI refuses (and writes into what it is given)
    const held = heldOf(processor, 'crm')!;
    assert.deepEqual(held.components, Object.fromEntries(next.components.map((c) => [c.id, c])), 'the components');
    assert.ok(sameJson(held.data, next.data ?? {}), 'the data');
    assert.deepEqual(byId(applyMessages(before, messages, 'crm')), byId(next), `the state follows (${kinds.length})`);
    before = next;
  }
  assert.deepEqual(kinds[0], ['createSurface', 'updateComponents', 'updateDataModel'], 'made once');
  assert.ok(
    kinds[1]?.every((k) => k === 'updateDataModel'),
    `a sort is data: ${kinds[1]?.join(', ')}`,
  );
  assert.ok(!kinds[2].includes('createSurface'), `a row more is data: ${kinds[2].join(', ')}`);
  assert.ok(!kinds[3].includes('createSurface'), `a total added is components added: ${kinds[3].join(', ')}`);
  assert.equal(kinds[4][0], 'deleteSurface', 'a component gone makes the surface again');
  assert.ok(sent < whole, `the stream is smaller than the states: ${sent} of ${whole}`);
});

test("a surface's creation keeps what else it said (its theme, sendDataModel): a state made again says it too, and a change of it makes the surface again", () => {
  const made = [
    {
      version: 'v0.9',
      createSurface: {
        surfaceId: 's',
        catalogId: BASIC_CATALOG,
        theme: { primaryColor: '#123456' },
        sendDataModel: true,
      },
    },
    {
      version: 'v0.9',
      updateComponents: { surfaceId: 's', components: [{ id: 'root', component: 'Text', text: 'hi' }] },
    },
  ];
  const s = state(applyMessages(undefined, made));
  assert.deepEqual(s.created, { theme: { primaryColor: '#123456' }, sendDataModel: true });
  assert.deepEqual(messagesOf(s)[0], made[0]);
  assert.deepEqual(stateOf(made), s);
  const kinds = surfaceDelta(s, { ...s, created: { sendDataModel: false } }).map((m) => Object.keys(m)[1]);
  assert.deepEqual(kinds, ['deleteSurface', 'createSurface', 'updateComponents']);
  assert.equal(stateOf([{ version: 'v0.9', updateComponents: { surfaceId: 's', components: [] } }]), undefined);
});

test('messages for many surfaces apply each to its own; a surface deleted leaves the map; a message naming none is passed over', () => {
  const two = [
    ...surfaceOf('a', BASIC_CATALOG, [{ id: 'root', component: 'Text', text: 'A' }]),
    ...surfaceOf('b', BASIC_CATALOG, [{ id: 'root', component: 'Text', text: 'B' }], { n: 1 }),
  ];
  const after = surfacesAfter(new Map(), [...two, { version: 'v0.9', note: 'none' }]);
  assert.deepEqual([...after.keys()], ['a', 'b']);
  assert.deepEqual(after.get('b')?.data, { n: 1 });
  const fewer = surfacesAfter(after, [
    { version: 'v0.9', deleteSurface: { surfaceId: 'a' } },
    { version: 'v0.9', updateDataModel: { surfaceId: 'b', path: '/n', value: 2 } },
  ]);
  assert.deepEqual([...fewer.keys()], ['b']);
  assert.deepEqual(fewer.get('b')?.data, { n: 2 });
  assert.deepEqual([...after.keys()], ['a', 'b'], 'the map given is left as it was');
  assert.equal(surfaceIdOf({ version: 'v0.9' }), undefined);
});

test("no data model path goes through a prototype: checkMessages refuses it, and the write itself won't take it", () => {
  const made = surfaceOf('s', BASIC_CATALOG, [{ id: 'root', component: 'Text', text: 'x' }]);
  for (const path of ['/__proto__/polluted', '/a/constructor/prototype/polluted', '/prototype', '/x/~1/__proto__']) {
    const at = path.replace('/~1/', '/').split('/').slice(1); // what the pointer names, as A2UI reads it
    const named = at.some((segment) => ['__proto__', 'constructor', 'prototype'].includes(segment));
    const checked = checkMessages([...made, { version: 'v0.9', updateDataModel: { surfaceId: 's', path, value: 1 } }]);
    assert.equal(checked.ok, !named, path);
    if (!checked.ok) assert.match(checked.errors.join('\n'), /names __proto__, constructor or prototype/);
  }
  // applied without a check, as a host could: refused, and nothing anywhere changed
  assert.throws(
    () =>
      applyMessages(undefined, [
        ...made,
        { version: 'v0.9', updateDataModel: { surfaceId: 's', path: '/__proto__/polluted', value: 1 } },
      ] as never),
    /no write goes through \/__proto__\/polluted/,
  );
  assert.equal(({} as Record<string, unknown>).polluted, undefined, 'no object of this process has it');
  assert.equal(unsafePath('/results/r3'), false);
  assert.equal(unsafePath('/results/__proto__'), true);
  assert.equal(unsafePath('/results/~0constructor'), false, '~0 is ~: the segment is ~constructor');
});

test('a path names one place, as RFC 6901 and A2UI read it: an item of a list by its index as written, no segment empty', () => {
  assert.deepEqual(pointerOf(''), []);
  assert.deepEqual(pointerOf('/'), []);
  assert.deepEqual(pointerOf('/a~1b/~0c/~01'), ['a/b', '~c', '~1']);
  for (const path of ['//', '/a//b', '/a/', 'a/b', '/a/~2', '/~'])
    assert.equal(
      pointerOf(path),
      undefined,
      `${path}: A2UI's data model passes over an empty segment, or it is no pointer`,
    );
  const made = surfaceOf('s', BASIC_CATALOG, [{ id: 'root', component: 'Text', text: 'x' }], {
    list: [{ n: 0 }, { n: 1 }],
    rec: { n: 2 },
    note: 'x',
  });
  const write = (path: string, value?: unknown) => [
    ...made,
    { version: 'v0.9', updateDataModel: { surfaceId: 's', path, ...(value === undefined ? {} : { value }) } },
  ];
  const data = (path: string, value?: unknown) => applyMessages(undefined, write(path, value))?.data;
  const before = { list: [{ n: 0 }, { n: 1 }], rec: { n: 2 }, note: 'x' };
  // a list's item by 0 or a digit 1 to 9 and more digits only: no other spelling of it, and nothing past a list's most
  for (const index of ['01', '00', '-', '+1', ' 1', '1 ', '1.0', '0e0', '0x1', '1e0', String(MAX_LIST_ITEMS)])
    for (const path of [`/list/${index}`, `/list/${index}/n`])
      assert.throws(() => data(path, 9), /isn't an index of the list there|a list holds at most/, path);
  assert.deepEqual(data('/list/1/n', 9), { ...before, list: [{ n: 0 }, { n: 9 }] });
  assert.deepEqual(data('/list/2', 7), { ...before, list: [{ n: 0 }, { n: 1 }, 7] });
  // an object's key is the segment as written, digits or not
  assert.deepEqual(data('/rec/01', 3), { ...before, rec: { n: 2, '01': 3 } });
  // a place made for a write is a list where the next segment is an index, as A2UI makes one
  assert.deepEqual(data('/new/0/a', 1)?.new, [{ a: 1 }]);
  assert.deepEqual(data('/new/00/a', 1)?.new, { '00': { a: 1 } });
  // what isn't there is removed by nothing, and nothing is made for it; no write goes through a value
  assert.deepEqual(data('/gone/a/b'), before);
  assert.deepEqual(data('/list/01'), before);
  assert.throws(() => data('/note/a', 1), /note holds a value, and no write goes through one/);
  // checkMessages refuses what isn't a pointer, before anything applies it
  for (const path of ['//', '/list//1', '/list/1/']) {
    const checked = checkMessages(write(path, 1));
    assert.equal(checked.ok, false, path);
    if (!checked.ok) assert.match(checked.errors.join('\n'), /isn't a JSON Pointer/);
  }
});

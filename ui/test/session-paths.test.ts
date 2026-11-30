// The places a host keeps in a session's data model, held by the same reading of a path as the write that would change
// them, the session's own and a stock A2UI window's alike; and what a session holds across sends, bounded in all. All
// synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fc from 'fast-check';
import { BASIC_CATALOG, surfaceOf } from '../src/catalog-id.js';
import { MAX_SESSION_CHARS, MAX_SESSION_COMPONENTS } from '../src/server/limits.js';
import { SurfaceSession } from '../src/server/session.js';
import { stockProcessor } from './stock-a2ui.js';

const KEPT = ['/results/1', '/records/open'];
const START = { results: [{ n: 0 }, { n: 1 }, { n: 2 }], records: { open: { id: 'r1' }, closed: {} }, note: 'x' };
const made = () => surfaceOf('s', BASIC_CATALOG, [{ id: 'root', component: 'Text', text: 'x' }], START);
const write = (path: string, value?: unknown, surfaceId = 's') => ({
  version: 'v0.9',
  updateDataModel: { surfaceId, path, ...(value === undefined ? {} : { value }) },
});
/** The value at a pointer as A2UI's data model reads it, for the places kept (no escapes in them). */
const at = (data: unknown, path: string) =>
  path
    .slice(1)
    .split('/')
    .reduce<unknown>((v, segment) => (v as Record<string, unknown> | undefined)?.[segment], data);

/** A session holding the start, with a stock A2UI processor beside it that has what its window was sent. */
function opened() {
  const session = new SurfaceSession([BASIC_CATALOG], {}, KEPT);
  const window = stockProcessor([]);
  assert.ok(session.send(made(), 'host').ok);
  window.processMessages(made());
  const surface = () => window.model.getSurface('s') as unknown as { dataModel: { get(path: string): unknown } };
  return { session, window, shown: () => surface().dataModel.get('/') };
}

test("an agent's write that names a host's item of a list in any other spelling is refused, and nothing of its send applies", () => {
  const { session } = opened();
  for (const path of [
    '/results/01',
    '/results/01/n',
    '/results/1.0',
    '/results/+1',
    '/results/ 1',
    '/results/1e0',
    '/results/0x1',
    '//',
    '/results//1',
    '//results/1',
    '/records//open',
    '/results/1/',
  ]) {
    const sent = session.send([write('/note', 'y'), write(path, { n: 99 })]);
    assert.equal(sent.ok, false, path);
    assert.deepEqual(session.states()[0]?.data, START, `${path}: nothing applied`);
  }
  // the item beside it is the agent's
  assert.ok(session.send([write('/results/2/n', 5)]).ok);
  assert.deepEqual(at(session.states()[0]?.data, '/results/2/n'), 5);
});

test("whatever an agent writes, the host's places hold what the host wrote, in the session and in a window; and a window holds what the session does", () => {
  const segments = ['results', 'records', 'open', 'closed', 'note', 'x', '0', '1', '2', '01', '00', '-', '+1', ' 1'];
  const segment = fc.constantFrom(
    ...segments,
    '1.0',
    '0e0',
    '',
    '~0',
    '~1',
    '~2',
    'results~1open',
    '__proto__',
    '8192',
  );
  const path = fc
    .tuple(fc.boolean(), fc.array(segment, { maxLength: 4 }))
    .map(([lead, segments]) => (lead ? '/' : '') + segments.join('/'));
  const value = fc.constantFrom(undefined, null, 7, 'text', { n: 9 }, [5], [{ n: 8 }]);
  let accepted = 0;
  fc.assert(
    fc.property(fc.array(fc.tuple(path, value), { minLength: 1, maxLength: 3 }), (writes) => {
      const { session, window, shown } = opened();
      const messages = writes.map(([p, v]) => write(p, v));
      const sent = session.send(messages);
      // what the session takes, a stock A2UI processor validating strictly takes too: it throws on anything else
      if (sent.ok) {
        accepted++;
        window.processMessages(structuredClone(messages) as never);
      }
      const model = session.states()[0]?.data;
      for (const kept of KEPT) {
        assert.deepEqual(at(model, kept), at(START, kept), `the session's ${kept}`);
        assert.deepEqual(at(shown(), kept), at(START, kept), `the window's ${kept}`);
      }
      assert.deepEqual(shown(), model, 'the window holds what the session holds');
    }),
    { numRuns: 2000 },
  );
  assert.ok(accepted > 100, `the agent's writes were taken too: ${accepted}`);
});

test('a session holds at most so many components and so much JSON across its sends; past either, a send applies nothing', () => {
  const texts = (n: number) => [
    { id: 'root', component: 'Text', text: 'x' },
    ...Array.from({ length: n - 1 }, (_, i) => ({ id: `t${i}`, component: 'Text', text: 'x' })),
  ];
  // surface after surface, each within a batch's limits and a surface's, stops at the session's components
  const session = new SurfaceSession([BASIC_CATALOG], {});
  const each = 2000;
  let surfaces = 0;
  while ((surfaces + 1) * each <= MAX_SESSION_COMPONENTS)
    assert.ok(session.send(surfaceOf(`a${surfaces++}`, BASIC_CATALOG, texts(each))).ok, String(surfaces));
  const over = session.send(surfaceOf('more', BASIC_CATALOG, texts(each)));
  assert.equal(over.ok, false);
  if (!over.ok) assert.match(over.errors.join('\n'), /at most 8192 components in all of a session's surfaces/);
  assert.equal(session.states().length, surfaces, 'nothing of it applied');
  // and one surface grown batch after batch stops where a window couldn't be sent it again
  const one = new SurfaceSession([BASIC_CATALOG], {});
  const more = (from: number) =>
    Array.from({ length: 5000 }, (_, i) => ({ id: `m${from + i}`, component: 'Text', text: 'x' }));
  assert.ok(one.send(surfaceOf('g', BASIC_CATALOG, texts(1))).ok);
  assert.ok(one.send([{ version: 'v0.9', updateComponents: { surfaceId: 'g', components: more(0) } }]).ok);
  const grown = one.send([{ version: 'v0.9', updateComponents: { surfaceId: 'g', components: more(5000) } }]);
  assert.equal(grown.ok, false);
  if (!grown.ok) assert.match(grown.errors.join('\n'), /the surface g would exceed the rendering limits/);
  assert.equal(one.states()[0]?.components.length, 5001, 'nothing of it applied');
  // data, written place by place, stops at the session's characters
  const data = new SurfaceSession([BASIC_CATALOG], {});
  assert.ok(data.send(surfaceOf('b', BASIC_CATALOG, [{ id: 'root', component: 'Text', text: 'x' }])).ok);
  const chunk = 'x'.repeat(900_000);
  let i = 0,
    refused: string[] = [];
  for (; i < 10; i++) {
    const sent = data.send([write(`/p${i}`, chunk, 'b')]);
    if (!sent.ok) {
      refused = sent.errors;
      break;
    }
  }
  assert.equal(i, Math.floor(MAX_SESSION_CHARS / chunk.length), 'as many chunks as fit');
  assert.match(refused.join('\n'), /characters of JSON in all of a session's surfaces/);
  // a surface deleted makes room again
  assert.ok(data.send([{ version: 'v0.9', deleteSurface: { surfaceId: 'b' } }]).ok);
  assert.ok(data.send(surfaceOf('c', BASIC_CATALOG, [{ id: 'root', component: 'Text', text: chunk }])).ok);
});

import test from '../testing/runner.ts';
import assert from '../testing/assert.ts';
import { readView, keepView, savedViews } from './views.ts';

test('free-form views have one to four panes and survive reopening only when explicitly kept', () => {
  const docs = {
    title: 'Analysis',
    panes: [
      { title: 'Sales', html: '<canvas></canvas><script>draw()</script>' },
      { title: 'Notes', html: '<p>Two regions</p>' },
    ],
  };
  assert.deepEqual(readView(docs), docs);
  for (const panes of [
    [],
    Array(5).fill(docs.panes[0]),
    [{ title: '', html: 'x' }],
    [{ title: 'x', html: ' ' }],
    [{ title: 'x', html: 'x'.repeat(131073) }],
  ])
    assert.equal(readView({ ...docs, panes }), undefined);
  const data = new Map<string, string>();
  const store: Storage = {
    get length() {
      return data.size;
    },
    key: (i) => [...data.keys()][i] ?? null,
    getItem: (key) => data.get(key) ?? null,
    setItem: (key, value) => {
      data.set(key, value);
    },
    removeItem: (key) => {
      data.delete(key);
    },
    clear: () => data.clear(),
  };
  assert.equal(savedViews(store).size, 0);
  keepView(store, 'id', docs);
  assert.deepEqual(savedViews(store).get('id'), docs);
  keepView(store, 'id', null);
  assert.equal(savedViews(store).size, 0);
});

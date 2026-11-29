// skalet/core and skalet/ui are Skalet's core and UI as they are: every subpath of @skalet/core's and @skalet/ui's
// exports is one of the SDK's, under core/ and ui/, made of a module that exports all of it. In Node, the core's, the
// UI's protocol module's and the UI's server's are the same values.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

type Manifest = { exports: Record<string, { default: string }> };
const read = (file: string) => JSON.parse(readFileSync(new URL(file, import.meta.url), 'utf8')) as Manifest;
const sdk = read('../package.json');

test("each subpath of the core and the UI is the SDK's, a module that exports all of it", () => {
  for (const [name, own] of [
    ['core', read('../../core/package.json')],
    ['ui', read('../../ui/package.json')],
  ] as const) {
    for (const sub of Object.keys(own.exports)) {
      const path = sub === '.' ? `./${name}` : `./${name}${sub.slice(1)}`;
      const entry = sdk.exports[path];
      assert.ok(entry, `skalet${path.slice(1)}`);
      const source = entry.default.replace('./dist/src/', '../src/').replace(/\.js$/, '.ts');
      const target = `@skalet/${name}${sub === '.' ? '' : sub.slice(1)}`;
      assert.match(
        readFileSync(new URL(source, import.meta.url), 'utf8'),
        new RegExp(`^export \\* from '${target}';$`, 'm'),
      );
    }
  }
  const mirrored = Object.keys(sdk.exports).filter((path) => path !== '.');
  assert.equal(mirrored.length, 7, 'no subpath of its own besides the app');
});

test("in Node, the core's, the UI's and the UI's server's values are the SDK's", async () => {
  const pairs = [
    [await import('../src/core.ts'), await import('@skalet/core')],
    [await import('../src/core-runtime.ts'), await import('@skalet/core/runtime')],
    [await import('../src/ui.ts'), await import('@skalet/ui')],
    [await import('../src/ui-server.ts'), await import('@skalet/ui/server')],
  ] as const;
  for (const [viaSkalet, own] of pairs) {
    assert.deepEqual(Object.keys(viaSkalet).sort(), Object.keys(own).sort());
    for (const key of Object.keys(own)) assert.equal(Reflect.get(viaSkalet, key), Reflect.get(own, key), key);
  }
});

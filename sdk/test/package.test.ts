// The SDK's package as an app installs it: the core and the UI are its optional peers, which the app adds itself, in
// ranges that take the versions beside it in this repository; the links to them are for developing the SDK here only.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

type Manifest = {
  version: string;
  dependencies?: Record<string, string>;
  devDependencies?: Record<string, string>;
  peerDependencies?: Record<string, string>;
  peerDependenciesMeta?: Record<string, { optional?: boolean }>;
};

const read = (path: string) => JSON.parse(readFileSync(new URL(path, import.meta.url), 'utf8')) as Manifest;

/** Whether a caret range takes a version, as npm reads one below 1.0: the same minor, at or past its patch. A patch of
 *  the core or the UI needs no new release of the SDK; a minor (a change below 1.0 may break) does. */
function accepts(range: string, version: string): boolean {
  const want = /^\^0\.(\d+)\.(\d+)$/.exec(range);
  const have = /^0\.(\d+)\.(\d+)$/.exec(version);
  return !!want && !!have && want[1] === have[1] && Number(have[2]) >= Number(want[2]);
}
const sdk = read('../package.json');

test("the core and the UI are the SDK's optional peers, in ranges that take the versions beside it", () => {
  assert.equal(sdk.dependencies, undefined, 'no dependency an app would get as a sub-dependency');
  for (const [name, folder] of [
    ['@skalet/core', '../../core/package.json'],
    ['@skalet/ui', '../../ui/package.json'],
  ] as const) {
    assert.ok(
      accepts(sdk.peerDependencies?.[name] ?? '', read(folder).version),
      `${name} accepts the version beside it`,
    );
    assert.equal(sdk.peerDependenciesMeta?.[name]?.optional, true, `${name} is optional: an app adds what it uses`);
    assert.match(sdk.devDependencies?.[name] ?? '', /^link:\.\.\//, `${name} is linked here, for the SDK's own tests`);
  }
});

test('a peer range takes a patch beside it and refuses another minor, below 1.0 as npm reads it', () => {
  assert.equal(accepts('^0.3.0', '0.3.1'), true);
  assert.equal(accepts('^0.3.1', '0.3.0'), false);
  assert.equal(accepts('^0.3.0', '0.4.0'), false);
  assert.equal(accepts('0.3.0', '0.3.0'), false, 'a pin is no range');
});

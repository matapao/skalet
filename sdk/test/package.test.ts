// The SDK's package as an app installs it: the core and the UI are its optional peers, which the app adds itself, at
// the versions beside it in this repository; the links to them are for developing the SDK here only.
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
const sdk = read('../package.json');

test("the core and the UI are the SDK's optional peers, at the versions beside it", () => {
  assert.equal(sdk.dependencies, undefined, 'no dependency an app would get as a sub-dependency');
  for (const [name, folder] of [
    ['@skalet/core', '../../core/package.json'],
    ['@skalet/ui', '../../ui/package.json'],
  ] as const) {
    assert.equal(sdk.peerDependencies?.[name], '^' + read(folder).version, name);
    assert.equal(sdk.peerDependenciesMeta?.[name]?.optional, true, `${name} is optional: an app adds what it uses`);
    assert.match(sdk.devDependencies?.[name] ?? '', /^link:\.\.\//, `${name} is linked here, for the SDK's own tests`);
  }
});

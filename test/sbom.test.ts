// The SDK's SBOM (scripts/sbom-sdk.mjs, which publish.yml runs): the SDK is its root, the core and the UI its optional
// components, each with what it brings, and the dependencies say who brings what.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { sdkSbom } from '../scripts/sbom-sdk.mjs';

const script = path.join(import.meta.dirname, '..', 'scripts', 'sbom-sdk.mjs');

/** A package's SBOM as pnpm sbom writes it: its root, its packages, and each one's dependencies. */
function pnpmSbom(root: string, packages: Record<string, string[]>, rootDependsOn: string[]) {
  return {
    $schema: 'http://cyclonedx.org/schema/bom-1.7.schema.json',
    bomFormat: 'CycloneDX',
    specVersion: '1.7',
    serialNumber: 'urn:uuid:' + root,
    version: 1,
    metadata: { component: { type: 'library', name: root, 'bom-ref': root, licenses: [{ license: { id: 'MIT' } }] } },
    components: Object.keys(packages).map((ref) => ({ type: 'library', name: ref, 'bom-ref': ref })),
    dependencies: [
      { ref: root, dependsOn: rootDependsOn },
      ...Object.entries(packages).map(([ref, dependsOn]) => ({ ref, dependsOn })),
    ],
  };
}

const sdk = pnpmSbom('pkg:npm/skalet@0.1.4', {}, []);
const core = pnpmSbom(
  'pkg:npm/%40skalet/core@0.8.3',
  { 'pkg:npm/zod@4.6.7': [], 'pkg:npm/ajv@8.20.0': ['pkg:npm/fast-uri@3.1.0'], 'pkg:npm/fast-uri@3.1.0': [] },
  ['pkg:npm/ajv@8.20.0', 'pkg:npm/zod@4.6.7'],
);
const ui = pnpmSbom('pkg:npm/%40skalet/ui@0.3.3', { 'pkg:npm/zod@4.6.7': [], 'pkg:npm/lit@3.3.3': [] }, [
  'pkg:npm/lit@3.3.3',
  'pkg:npm/zod@4.6.7',
]);

test("the SDK's SBOM has the SDK as its root, and the core and the UI as its optional components", () => {
  const merged = sdkSbom(sdk, [core, ui]);
  assert.deepEqual(merged.metadata, sdk.metadata, "the root is the SDK's own, as pnpm wrote it");
  assert.equal(merged.serialNumber, sdk.serialNumber);
  assert.deepEqual(
    merged.components?.map((c) => [c['bom-ref'], c.scope]),
    [
      ['pkg:npm/%40skalet/core@0.8.3', 'optional'],
      ['pkg:npm/zod@4.6.7', 'optional'],
      ['pkg:npm/ajv@8.20.0', 'optional'],
      ['pkg:npm/fast-uri@3.1.0', 'optional'],
      ['pkg:npm/%40skalet/ui@0.3.3', 'optional'],
      ['pkg:npm/lit@3.3.3', 'optional'],
    ],
    'each package once, a package both bring (zod) too',
  );
  assert.deepEqual(merged.dependencies, [
    { ref: 'pkg:npm/skalet@0.1.4', dependsOn: ['pkg:npm/%40skalet/core@0.8.3', 'pkg:npm/%40skalet/ui@0.3.3'] },
    { ref: 'pkg:npm/%40skalet/core@0.8.3', dependsOn: ['pkg:npm/ajv@8.20.0', 'pkg:npm/zod@4.6.7'] },
    { ref: 'pkg:npm/zod@4.6.7', dependsOn: [] },
    { ref: 'pkg:npm/ajv@8.20.0', dependsOn: ['pkg:npm/fast-uri@3.1.0'] },
    { ref: 'pkg:npm/fast-uri@3.1.0', dependsOn: [] },
    { ref: 'pkg:npm/%40skalet/ui@0.3.3', dependsOn: ['pkg:npm/lit@3.3.3', 'pkg:npm/zod@4.6.7'] },
    { ref: 'pkg:npm/lit@3.3.3', dependsOn: [] },
  ]);
});

test("a package the SDK brings itself keeps its own entry and scope, and one two graphs name has both's dependencies", () => {
  const own = pnpmSbom('pkg:npm/skalet@0.1.4', { 'pkg:npm/zod@4.6.7': ['pkg:npm/a@1.0.0'] }, ['pkg:npm/zod@4.6.7']);
  const merged = sdkSbom(own, [core]);
  assert.deepEqual(
    merged.components?.find((c) => c['bom-ref'] === 'pkg:npm/zod@4.6.7'),
    { type: 'library', name: 'pkg:npm/zod@4.6.7', 'bom-ref': 'pkg:npm/zod@4.6.7' },
    'required, as the SDK has it',
  );
  assert.deepEqual(merged.dependencies?.[0], {
    ref: 'pkg:npm/skalet@0.1.4',
    dependsOn: ['pkg:npm/%40skalet/core@0.8.3', 'pkg:npm/zod@4.6.7'],
  });
  assert.deepEqual(
    merged.dependencies?.find((d) => d.ref === 'pkg:npm/zod@4.6.7'),
    { ref: 'pkg:npm/zod@4.6.7', dependsOn: ['pkg:npm/a@1.0.0'] },
  );
});

test('anything but a CycloneDX SBOM with a root component is refused, by its name', () => {
  assert.throws(() => sdkSbom({ bomFormat: 'SPDX' }, [core]), /the SDK is not a CycloneDX SBOM/);
  assert.throws(() => sdkSbom(sdk, [core, null]), /peer 2 is not a CycloneDX SBOM/);
  assert.throws(() => sdkSbom(sdk, [{ bomFormat: 'CycloneDX', metadata: {} }]), /peer 1 is not/);
});

test('the command reads the three files and writes the SBOM, and says how to call it when it is called wrong', (t) => {
  const folder = mkdtempSync(path.join(tmpdir(), 'skalet-sbom-'));
  t.after(() => rmSync(folder, { recursive: true, force: true }));
  const files = Object.entries({ sdk, core, ui }).map(([name, doc]) => {
    const file = path.join(folder, `${name}.cdx.json`);
    writeFileSync(file, JSON.stringify(doc));
    return file;
  });
  const out = spawnSync(process.execPath, [script, ...files], { encoding: 'utf8' });
  assert.equal(out.status, 0, out.stderr);
  assert.deepEqual(JSON.parse(out.stdout), sdkSbom(sdk, [core, ui]));
  const wrong = spawnSync(process.execPath, [script, files[0] ?? ''], { encoding: 'utf8' });
  assert.equal(wrong.status, 2);
  assert.match(wrong.stderr, /^usage: /);
});

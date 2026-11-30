// The SDK's SBOM, for its release (publish.yml): the SDK's own (pnpm sbom in sdk/) as the root, with the core and the UI,
// its optional peers, as its components, each with the packages it brings and their dependencies. pnpm can't write it,
// as the SDK has the core and the UI only as peers (linked, while it is developed here), which it leaves out.
//   node scripts/sbom-sdk.mjs <sdk.cdx.json> <core.cdx.json> <ui.cdx.json> > skalet.cdx.json
import { readFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';

/**
 * @typedef {{ 'bom-ref': string, scope?: string, [key: string]: unknown }} Component
 * @typedef {{ ref: string, dependsOn?: string[] }} Dependency
 * @typedef {{ bomFormat: string, metadata: { component: Component, [key: string]: unknown },
 *   components?: Component[], dependencies?: Dependency[], [key: string]: unknown }} Bom
 */

/**
 * A CycloneDX document with a root component, or a refusal that names it.
 * @param {unknown} value
 * @param {string} name
 * @returns {Bom}
 */
function bom(value, name) {
  const doc = /** @type {Partial<Bom> | null} */ (typeof value === 'object' ? value : null);
  if (doc?.bomFormat !== 'CycloneDX' || typeof doc.metadata?.component?.['bom-ref'] !== 'string')
    throw new Error(`${name} is not a CycloneDX SBOM with a root component`);
  return /** @type {Bom} */ (doc);
}

/**
 * The SDK's SBOM: its own, with each peer's root and components as its optional components (the SDK's own come first and
 * keep their scope), and the dependencies of all of them, the SDK's root depending on each peer.
 * @param {unknown} sdkBom the SDK's own, from pnpm sbom in sdk/
 * @param {unknown[]} peerBoms the core's and the UI's, each from pnpm sbom in its folder
 * @returns {Bom}
 */
export function sdkSbom(sdkBom, peerBoms) {
  const sdk = bom(sdkBom, 'the SDK');
  const peers = peerBoms.map((peer, i) => bom(peer, `peer ${String(i + 1)}`));
  const root = sdk.metadata.component['bom-ref'];

  /** @type {Map<string, Component>} */
  const components = new Map();
  for (const component of sdk.components ?? []) components.set(component['bom-ref'], component);
  for (const peer of peers)
    for (const component of [peer.metadata.component, ...(peer.components ?? [])])
      if (!components.has(component['bom-ref']) && component['bom-ref'] !== root)
        components.set(component['bom-ref'], { ...component, scope: 'optional' });

  /** @type {Map<string, Set<string>>} */
  const dependencies = new Map();
  const add = (/** @type {string} */ ref, /** @type {string[]} */ on) => {
    const set = dependencies.get(ref) ?? new Set();
    for (const one of on) set.add(one);
    dependencies.set(ref, set);
  };
  for (const { ref, dependsOn = [] } of [sdk, ...peers].flatMap((doc) => doc.dependencies ?? [])) add(ref, dependsOn);
  add(
    root,
    peers.map((peer) => peer.metadata.component['bom-ref']),
  );

  return {
    ...sdk,
    components: [...components.values()],
    dependencies: [...dependencies].map(([ref, on]) => ({ ref, dependsOn: [...on].sort() })),
  };
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  const [sdk, ...peers] = process.argv.slice(2);
  if (!sdk || peers.length === 0) {
    console.error('usage: node scripts/sbom-sdk.mjs <sdk.cdx.json> <peer.cdx.json>…');
    process.exit(2);
  }
  const read = (/** @type {string} */ file) => /** @type {unknown} */ (JSON.parse(readFileSync(file, 'utf8')));
  process.stdout.write(JSON.stringify(sdkSbom(read(sdk), peers.map(read)), null, 2) + '\n');
}

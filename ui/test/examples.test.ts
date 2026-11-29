// The example (examples/protocol.ts) runs as it says: an agent drives a surface and hears the person, and a
// connector's app is the provider's own, the one registered with skalet/ui, or none, by the app's choice.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import { choosingAConnectorsApp, drivingASurface } from '../examples/protocol.js';
import { BASIC_CATALOG } from '../src/catalog-id.js';

test("an agent learns the window's catalogs, sends a form, hears the person's action and answers it", async () => {
  const { catalogs, heard, greeting } = await drivingASurface();
  assert.deepEqual(catalogs, { 'v0.9': { supportedCatalogIds: [BASIC_CATALOG] } });
  assert.equal((heard as { messages: unknown[] }).messages.length, 1);
  assert.equal(greeting, 'Hello, Ada');
});

test("a connector's app follows the app's choice: the provider's own, the one registered with skalet/ui, or none", async () => {
  assert.deepEqual(await choosingAConnectorsApp(), {
    native: '<p>the tracker’s own list</p>',
    registered: '<p>the app’s own board</p>',
    off: 'none',
  });
});

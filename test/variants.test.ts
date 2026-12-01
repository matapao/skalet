// The web build of each variant (internal/webui/dist/<variant>, scripts/build.mjs): the first's launcher holds none of
// the parts it leaves out, the network, inference, another Skalet and the About section, and has no door page; the
// full's holds every one.
import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';
import path from 'node:path';
import test from 'node:test';

const dist = path.join(import.meta.dirname, '..', 'internal', 'webui', 'dist');
const launcher = (variant: string) => readFileSync(path.join(dist, variant, 'launcher', 'app.js'), 'utf8');

/** Words only each left-out part's code has. */
const PARTS = {
  network: ['Let devices on this network open guest apps', 'Copy the guests’ address', 'Let guests in'],
  inference: ['/api/inference'],
  another: ['Another Skalet'],
  about: ["'About'", '"About"'],
};

test('the first variant’s launcher holds none of the parts it leaves out, and has no door', () => {
  const first = launcher('first');
  for (const [part, words] of Object.entries(PARTS)) {
    for (const word of words) assert.ok(!first.includes(word), `${part}: “${word}” is in the first launcher`);
  }
  assert.ok(!existsSync(path.join(dist, 'first', 'door')), 'the first variant has the door’s page');
  assert.ok(first.includes('Suggestions') && first.includes('Runtimes'), 'the first launcher has its own settings');
});

test('the full variant’s launcher holds every part, and the door’s page', () => {
  const full = launcher('full');
  for (const [part, words] of Object.entries(PARTS)) {
    assert.ok(
      words.some((word) => full.includes(word)),
      `${part} isn't in the full launcher`,
    );
  }
  assert.ok(existsSync(path.join(dist, 'full', 'door', 'index.html')), 'the full variant has no door page');
});

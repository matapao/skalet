import assert from '../testing/assert.ts';
import { test } from '../testing/runner.ts';
import { sameApps } from './app-status.ts';

const app = {
  id: 'notes',
  name: 'Notes',
  version: '0.1.0',
  description: 'Notes.',
  icon: null,
  open: 'http://127.0.0.1:4110',
  listeners: [{ name: 'main', audience: 'owner', url: 'http://127.0.0.1:4110' }],
  problem: null,
};

test('the boxes stay while only an app’s problem changed', () => {
  const later = { ...app, problem: 'Its port is taken.' };
  assert.equal(sameApps([app], [later]), true);
});

test('the apps are drawn again once one came, went, moved or changed what its box shows', () => {
  const other = { ...app, id: 'other', name: 'Other' };
  assert.equal(sameApps([app], [app, other]), false);
  assert.equal(sameApps([app, other], [other, app]), false);
  assert.equal(sameApps([app], [{ ...app, version: '0.2.0' }]), false);
  assert.equal(sameApps([app], [{ ...app, open: null }]), false);
  assert.equal(sameApps([app], [{ ...app, listeners: [{ name: 'main', audience: 'owner', url: null }] }]), false);
  assert.equal(sameApps([], []), true);
});

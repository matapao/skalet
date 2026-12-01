// An app's dot (app-status.ts): needs before working before running, none for a static app or a service that isn't
// running; and whether a look again keeps the boxes, changing only dots and states.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { dotOf, sameApps } from './app-status.ts';

const running = { static: false, state: 'running', busy: 0, needs: 0 };

test('the dot says what waits for the person first, then work in progress, then that it runs', () => {
  assert.deepEqual(dotOf(running), { kind: 'running', label: 'Running' });
  assert.deepEqual(dotOf({ ...running, busy: 3 }), { kind: 'working', label: 'Working' });
  assert.deepEqual(dotOf({ ...running, needs: 1 }), { kind: 'needs', label: 'Needs you' });
  assert.deepEqual(dotOf({ ...running, busy: 2, needs: 1 }), { kind: 'needs', label: 'Needs you' });
  assert.deepEqual(
    dotOf({ static: false, state: 'running' }),
    { kind: 'running', label: 'Running' },
    'an older Skalet',
  );
});

test('a static app, or a service that is not running, has no dot, whatever it said last', () => {
  assert.equal(dotOf({ ...running, static: true, busy: 1 }), null);
  for (const state of ['stopped', 'starting', 'crashed']) assert.equal(dotOf({ ...running, state, needs: 1 }), null);
});

const app = {
  id: 'notes',
  name: 'Notes',
  version: '0.1.0',
  description: 'Notes.',
  icon: null,
  static: false,
  open: 'http://127.0.0.1:4110',
  tools: 0,
  toolsOn: false,
  listeners: [{ name: 'main', audience: 'owner', url: 'http://127.0.0.1:4110' }],
  state: 'running',
  problem: null,
  busy: 0,
  needs: 0,
};

test('the boxes stay while only what an app says of itself, its state or its problem changed', () => {
  const later = { ...app, state: 'crashed', problem: 'It ended.', busy: 4, needs: 2 };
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

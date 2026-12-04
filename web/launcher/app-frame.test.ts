import assert from '../testing/assert.ts';
import { test } from '../testing/runner.ts';
import { appFrame, siblingListeners } from './app-frame.ts';

const app = {
  id: 'desk',
  name: 'Desk',
  version: '0.1.0',
  description: 'A desk.',
  icon: null,
  open: 'http://127.0.0.1:4110',
  listeners: [
    { name: 'main', audience: 'owner', url: 'http://127.0.0.1:4110' },
    { name: 'frames', audience: 'owner', url: 'http://127.0.0.1:4111' },
    { name: 'previews', audience: 'owner', url: null },
    { name: 'guests', audience: 'lan', url: 'http://127.0.0.1:4112' },
  ],
  problem: null,
};

test("opening an app authorizes its other owner listeners that serve, never its guests' or the one opened", () => {
  assert.deepEqual(
    siblingListeners(app, 'main').map((l) => l.name),
    ['frames'],
  );
  assert.deepEqual(
    siblingListeners(app, 'frames').map((l) => l.name),
    ['main'],
  );
  assert.deepEqual(siblingListeners({ ...app, listeners: [app.listeners[0]] }, 'main'), []);
});

test('an app’s frame lets its page open a tab of its own, such as a provider’s sign-in, and nothing more', () => {
  const frame = appFrame('http://127.0.0.1:4999', 'http://127.0.0.1:4999/') as HTMLIFrameElement;
  assert.deepEqual([...frame.sandbox].sort(), [
    'allow-downloads',
    'allow-forms',
    'allow-modals',
    'allow-popups',
    'allow-popups-to-escape-sandbox',
    'allow-same-origin',
    'allow-scripts',
  ]);
});

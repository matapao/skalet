// A test file for setup.mjs's own test: its one test starts a timer, and leaves it running when LEAVE_TIMER is set. Left,
// it would keep the file's process for 20 s, long after setup.mjs ends it; and no longer, if setup.mjs ever didn't.
import test from 'node:test';

test('starts a timer', () => {
  const timer = setTimeout(() => {}, 20_000);
  if (!process.env.LEAVE_TIMER) clearTimeout(timer);
});

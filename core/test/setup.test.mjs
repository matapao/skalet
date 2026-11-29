import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import test from 'node:test';

const setup = fileURLToPath(new URL('./setup.mjs', import.meta.url));
const timer = fileURLToPath(new URL('./fixtures/timer.mjs', import.meta.url));

// The fixture run as package.json's test script runs a test file: by the runner, in a process of its own, setup.mjs
// first. This process is itself a test file's, which the runner marks in NODE_TEST_CONTEXT; a runner started with it
// would take itself for one too, and run nothing. A runner still going after 10 s is ended, without the words looked
// for, so the test fails rather than waits.
function runTimer(env) {
  const { NODE_TEST_CONTEXT: _ours, ...rest } = process.env;
  const options = { env: { ...rest, ...env }, timeout: 10_000 };
  return new Promise((resolve) => {
    execFile(process.execPath, ['--test', '--import', setup, timer], options, (error, stdout) => {
      resolve({ code: error?.code ?? 0, output: stdout });
    });
  });
}

test('a test file that leaves something open fails a second after its tests, naming what is open', async () => {
  const left = await runTimer({ LEAVE_TIMER: '1' });
  assert.equal(left.code, 1, left.output);
  assert.match(left.output, /timer\.mjs is still running 1000 ms after its tests, with this open: .*\bTimeout\b/);
  // And one that closes what it opened ends as it is.
  const closed = await runTimer({});
  assert.equal(closed.code, 0, closed.output);
  assert.doesNotMatch(closed.output, /still running/);
});

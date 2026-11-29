// What every test file's process starts with: package.json's test scripts load this first (`--import`) in each of
// them. The runner's own process doesn't load it.
import { relative } from 'node:path';
import { after } from 'node:test';
import fc from 'fast-check';

// UTC, whatever the computer's own time zone.
process.env.TZ = 'UTC';
// fast-check's cases are the same on every run, so the same code always gives the same answer. A property that fails
// prints its seed and path to rerun it; FAST_CHECK_SEED=<n> tries the cases of another seed.
fc.configureGlobal({ seed: Number(process.env.FAST_CHECK_SEED ?? 2026_11_26) });

// A test file's process ends by itself once its tests are done, each within a few milliseconds here. One still running
// a second later has something a test opened and never closed (a server, a process, a timer): the file fails and
// names what is open, its own output's pipes among them, rather than the run waiting on it, perhaps for ever. The wait
// is unref'd, so a process that ends doesn't wait for it.
const leakWaitMs = 1_000;
after(() => {
  setTimeout(() => {
    const byType = Map.groupBy(process.getActiveResourcesInfo(), (type) => type);
    const open = [...byType].map(([type, all]) => (all.length > 1 ? `${type} ×${all.length}` : type)).join(', ');
    const file = relative(process.cwd(), process.argv[1] ?? '');
    process.stderr.write(`${file} is still running ${leakWaitMs} ms after its tests, with this open: ${open}\n`);
    process.exit(1);
  }, leakWaitMs).unref();
});

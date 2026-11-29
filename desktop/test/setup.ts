// Every test process of the shell starts here (`node --test --import ./dist/test/setup.js`), so it gives the same
// answer on every machine and in every run: it runs in UTC, whatever the machine's zone (setup.test.ts holds it), and
// fast-check draws the same cases each time, from FC_SEED when it is set (to rerun a failure's seed, or explore).
import fc from 'fast-check';

process.env.TZ = 'UTC';
fc.configureGlobal({ seed: Number(process.env.FC_SEED ?? 2026) });

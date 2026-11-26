// Every TypeScript test process starts here (`node --test --import ./test/setup.ts`), so it gives the same answer on
// every machine and in every run (test/setup.test.ts holds it):
// - it runs in UTC, whatever the machine's zone;
// - fast-check draws the same cases each time, from FC_SEED when it is set (to rerun a failure's seed, or explore);
// - no Web Storage: Node 26 gives every process a sessionStorage, which the Spaces SDK would keep resume tokens in from
//   one test to the next. A test that needs storage passes its own (memoryStorage in web/spaces/testing/util.ts).
import fc from 'fast-check';

process.env.TZ = 'UTC';
fc.configureGlobal({ seed: Number(process.env.FC_SEED ?? 2026) });
for (const name of ['sessionStorage', 'localStorage']) {
  Object.defineProperty(globalThis, name, { value: undefined, configurable: true, writable: true });
}

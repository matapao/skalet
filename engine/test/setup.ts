// Every test process of the engine starts here (`node --test --import ./test/setup.ts`), so it gives the same answer on
// every machine and in every run (setup.test.ts holds it): it runs in UTC, whatever the machine's zone, and without
// Node 26's Web Storage, which would carry state from one test to the next.
process.env.TZ = 'UTC';
for (const name of ['sessionStorage', 'localStorage']) {
  Object.defineProperty(globalThis, name, { value: undefined, configurable: true, writable: true });
}

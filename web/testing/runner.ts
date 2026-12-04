import fc from './vendor/fast-check.js';
import {setEnvironment} from '../spaces/env.ts';

fc.configureGlobal({seed: 0x534b414c});
type Cleanup = () => unknown;

function context() {
  const cleanup: Cleanup[] = [];
  let now = 0;
  let id = 0;
  const queue = new Map<number, {at: number, run: () => void}>();

  function method(target: object, key: PropertyKey, replacement: (...args: any[]) => any) {
    const descriptor = Object.getOwnPropertyDescriptor(target, key);
    let calls = 0;
    const wrapper = Object.assign(function(this: unknown, ...args: unknown[]) {
      calls++;
      return replacement.apply(this, args);
    }, {mock: {callCount: () => calls}});
    Object.defineProperty(target, key, {configurable: true, writable: true, value: wrapper});
    cleanup.push(() => descriptor ? Object.defineProperty(target, key, descriptor) : Reflect.deleteProperty(target, key));
    return wrapper;
  }

  const timers = {
    enable(_options: {apis: string[]}) {
      method(globalThis, 'setTimeout', (run: () => void, ms = 0) => {
        queue.set(++id, {at: now + ms, run});
        return id;
      });
      method(globalThis, 'clearTimeout', (n: number) => queue.delete(n));
    },
    tick(ms: number) {
      const end = now + ms;
      for (;;) {
        const next = [...queue].sort((a, b) => a[1].at - b[1].at)[0];
        if (!next || next[1].at > end) break;
        queue.delete(next[0]);
        now = next[1].at;
        next[1].run();
      }
      now = end;
    },
  };
  return {
    after(fn: Cleanup) { cleanup.push(fn); },
    mock: {method, timers},
    async close() { for (const fn of cleanup.reverse()) await fn(); },
  };
}

export type TestContext = ReturnType<typeof context>;
type Case = {name: string, run: (t: TestContext) => unknown};
const cases: Case[] = [];
export function test(name: string, run: Case['run']) { cases.push({name, run}); }
export default test;

export async function run() {
  const failures: string[] = [];
  const later = globalThis.setTimeout.bind(globalThis);
  const clear = globalThis.clearTimeout.bind(globalThis);
  for (const [index, item] of cases.entries()) {
    document.body.textContent = (index + 1) + '/' + cases.length + ' ' + item.name;
    const t = context();
    // Each simulated member starts in its own page. Resume tests supply storage explicitly.
    t.after(setEnvironment({storage: () => null, location: () => undefined, window: () => undefined}));
    let timeout: number | undefined;
    try {
      await Promise.race([item.run(t), new Promise((_, reject) => {
        timeout = later(() => reject(new Error('Test timed out')), 15000);
      })]);
    } catch (error) {
      failures.push(item.name + ' — ' + String(error));
    } finally {
      clear(timeout);
      try { await t.close(); } catch (error) { failures.push(item.name + ' cleanup — ' + String(error)); }
    }
  }
  return {tests: cases.length, failures};
}

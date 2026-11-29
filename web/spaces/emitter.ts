// Typed events for a space: on(name, listener) returns the function that removes it. Each list is replaced on every
// change, so a listener may remove itself while it runs; one that throws is reported, and the others still run.
import { report } from './env.ts';

type Listener = (...args: never[]) => void;

export class Emitter<E extends { [K in keyof E]: Listener }> {
  #lists: Partial<Record<keyof E, readonly Listener[]>> = {};

  on<K extends keyof E>(name: K, listener: E[K]): () => void {
    if (typeof listener !== 'function') throw new TypeError('Spaces: a listener must be a function.');
    this.#lists[name] = [...(this.#lists[name] ?? []), listener];
    return () => {
      const list = this.#lists[name];
      if (list) this.#lists[name] = list.filter((fn) => fn !== listener);
    };
  }

  emit<K extends keyof E>(name: K, ...args: Parameters<E[K]>): void {
    for (const fn of this.#lists[name] ?? []) {
      try {
        (fn as (...a: Parameters<E[K]>) => void)(...args);
      } catch (error) {
        report(error);
      }
    }
  }

  /** Forgets every listener: the space has ended. */
  clear(): void {
    this.#lists = {};
  }
}

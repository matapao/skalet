/**
 * The parts of the JavaScript environment @skalet/net uses itself, looked up at run time: the page's address (for
 * ?net=), its document (the overlay, hidden pages), animation frames, timers and the monotonic clock. The same code
 * runs in browsers, workers and Node 24, so it depends on neither the DOM nor Node type declarations. The connection
 * itself is the Spaces SDK's.
 */

interface Listenable {
  addEventListener(type: string, listener: () => void): void;
  removeEventListener(type: string, listener: () => void): void;
}

interface Env {
  readonly location?: { readonly href?: string; readonly search?: string };
  readonly document?: Listenable & { readonly visibilityState?: string };
  readonly addEventListener?: Listenable['addEventListener'];
  readonly removeEventListener?: Listenable['removeEventListener'];
  readonly requestAnimationFrame?: (callback: (time: number) => void) => unknown;
  readonly performance: { now(): number };
  readonly TextDecoder: new () => { decode(input: Uint8Array): string };
  setTimeout(fn: () => void, ms: number): unknown;
  clearTimeout(id: unknown): void;
}

export const env = globalThis as unknown as Env;

/** Milliseconds from a monotonic clock. */
export function clock(): number {
  return env.performance.now();
}

/** Reports a listener's error, rethrown outside the call stack: it shows in the console, and can't break the loop. */
export function report(error: unknown): void {
  env.setTimeout(() => {
    throw error;
  }, 0);
}

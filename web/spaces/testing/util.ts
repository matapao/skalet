// For tests only: waiting for a condition, collecting a space's events, a session storage in memory, and the frames a
// page's socket sent or received, read back as JSON-RPC messages.
import type { StorageLike } from '../env.ts';
import type { Space, SpaceEvents } from '../types.ts';
import type { MemorySocket } from './socket.ts';

/** Waits until check passes, polling. */
export async function until(check: () => boolean, ms = 3000, what = 'the condition'): Promise<void> {
  const deadline = performance.now() + ms;
  while (!check()) {
    if (performance.now() > deadline) throw new Error('Timed out waiting for ' + what);
    await new Promise((done) => setTimeout(done, 5));
  }
}

export const wait = (ms: number): Promise<void> => new Promise((done) => setTimeout(done, ms));

/** Every event of these kinds a space emits, in order, as [name, ...args]. */
export function record(space: Space, names: readonly (keyof SpaceEvents)[]): unknown[][] {
  const seen: unknown[][] = [];
  for (const name of names) space.on(name, (...args: unknown[]) => seen.push([name, ...args]));
  return seen;
}

export function memoryStorage(): StorageLike & { readonly items: Map<string, string> } {
  const items = new Map<string, string>();
  return {
    items,
    getItem: (key) => items.get(key) ?? null,
    setItem: (key, value) => {
      items.set(key, value);
    },
    removeItem: (key) => {
      items.delete(key);
    },
  };
}

/** The JSON-RPC messages among a socket's frames. */
export function texts(frames: readonly (string | Uint8Array)[]): Record<string, unknown>[] {
  return frames.filter((f): f is string => typeof f === 'string').map((f) => JSON.parse(f) as Record<string, unknown>);
}

/** The binary frames among a socket's frames. */
export function binaries(frames: readonly (string | Uint8Array)[]): Uint8Array[] {
  return frames.filter((f): f is Uint8Array => typeof f !== 'string');
}

/** The newest socket in a set: the one a join just opened. */
export function newest(sockets: ReadonlySet<MemorySocket>): MemorySocket {
  const all = [...sockets];
  const last = all.at(-1);
  if (!last) throw new Error('No socket is open.');
  return last;
}

// shared-state-v1 in TypeScript, for a local space and the test server: each participant owns one JSON value, and
// the state is one object keyed by member id, in join order, each value as its sender wrote it. A value is bounded
// JSON (Zirbel's boundedJson) whose compact text fits in stateChars. Skalet runs the same rules in Go.
import type { Json } from './types.ts';

/** A value's compact JSON, in UTF-16 units: Zirbel's 4096 by default, and at most 65,536. */
const STATE_CHARS = 4096;
const MAX_STATE_CHARS = 65_536;
/** Bounded JSON: nesting below the root, values in all, a string's and a key's UTF-16 units. */
const BOUNDS = { depth: 8, values: 256, string: 2048, key: 128 } as const;
/** What a value over the bounds is rejected with, as invalid-action. */
export const STATE_REJECTED = 'Send a compact JSON state.';

/**
 * Whether value is bounded JSON: plain objects and arrays without holes, finite numbers, at most 256 values in all
 * (the root and every container count), nested at most 8 below the root, strings up to 2048 and keys up to 128
 * UTF-16 units. Zirbel's boundedJson (packages/sdk/bounded.ts).
 */
export function boundedJson(value: unknown, depth = 0, budget = { remaining: BOUNDS.values }): boolean {
  if (depth > BOUNDS.depth || --budget.remaining < 0) return false;
  if (typeof value === 'string') return value.length <= BOUNDS.string;
  if (value === null || typeof value === 'boolean') return true;
  if (typeof value === 'number') return Number.isFinite(value);
  if (typeof value !== 'object') return false;
  // JSON.stringify visits every index, holes too, which Object.keys skips: walk the indices and refuse holes.
  if (Array.isArray(value)) {
    if (value.length > budget.remaining) return false;
    for (let index = 0; index < value.length; index++) {
      if (!(index in value) || !boundedJson((value as unknown[])[index], depth + 1, budget)) return false;
    }
    return true;
  }
  const proto: unknown = Object.getPrototypeOf(value);
  if (proto !== Object.prototype && proto !== null) return false;
  for (const key of Object.keys(value)) {
    if (key.length > BOUNDS.key || !boundedJson((value as Record<string, unknown>)[key], depth + 1, budget)) {
      return false;
    }
  }
  return true;
}

/** A config's stateChars, or the default; throws for one out of range. */
export function stateChars(value: unknown): number {
  if (value === undefined) return STATE_CHARS;
  if (typeof value === 'number' && Number.isInteger(value) && value >= 1 && value <= MAX_STATE_CHARS) return value;
  throw new RangeError('Spaces: stateChars is a whole number from 1 to ' + MAX_STATE_CHARS + '.');
}

export class SharedState {
  readonly #chars: number;
  /** Participants in join order, and the value each has set. */
  readonly #order: string[] = [];
  readonly #values = new Map<string, Json>();
  #changed = false;

  constructor(chars = STATE_CHARS) {
    this.#chars = chars;
  }

  /** A participant joined: its value, once it sets one, takes its place in the order. */
  join(member: string): void {
    if (!this.#order.includes(member)) this.#order.push(member);
  }

  /** A participant left for good: its value goes. */
  leave(member: string): void {
    const at = this.#order.indexOf(member);
    if (at >= 0) this.#order.splice(at, 1);
    if (this.#values.delete(member)) this.#changed = true;
  }

  /** member's new value: null when taken, else the rejection's message. */
  act(member: string, value: unknown): string | null {
    if (!this.#order.includes(member)) return STATE_REJECTED;
    if (!boundedJson(value)) return STATE_REJECTED;
    const text = JSON.stringify(value);
    if (text.length > this.#chars) return STATE_REJECTED;
    this.#values.set(member, JSON.parse(text) as Json);
    this.#changed = true;
    return null;
  }

  /** Whether the state changed since the last tick. */
  tick(): boolean {
    const changed = this.#changed;
    this.#changed = false;
    return changed;
  }

  /** The state: a fresh object, keyed by member id in join order. */
  snapshot(): Json {
    const out: Record<string, Json> = {};
    for (const member of this.#order) {
      const value = this.#values.get(member);
      if (value !== undefined) out[member] = JSON.parse(JSON.stringify(value)) as Json;
    }
    return out;
  }
}

// A network space's clock: Skalet's time as the page last heard it (in the hello's result, and in each answer to
// space.time), taken as of half the round trip, and moved on since by the page's own clock.
import { env } from './env.ts';
import type { SpaceTime } from './types.ts';

export class SpaceClock {
  #sample = { at: 0, time: 0, rtt: 0 };

  /** Skalet's time, in the answer to a request that left at sent (by env.clock()). */
  heard(time: number, sent: number): void {
    const now = env.clock(),
      rtt = Math.max(0, now - sent);
    this.#sample = { at: now, time: time + rtt / 2, rtt };
  }

  now(): SpaceTime {
    const s = this.#sample;
    return { time: s.time + (env.clock() - s.at), rtt: s.rtt };
  }
}

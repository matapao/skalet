// For the sync() tests only, never bundled: a space with the binary lane on the Spaces test server, and the join
// options that reach it, so @skalet/net talks to it through the SDK with no sockets or ports; and small apps that
// expose sync()'s hooks.
import { SpacesServer } from '../../spaces/testing/server.ts';
import type { ConnectOptions, Hooks } from '../index.ts';

export { until, wait } from '../../spaces/testing/util.ts';

/** One space for up to capacity participants, and what connect() and sync()'s join need to reach it. */
export function memorySpace(capacity = 8) {
  const server = new SpacesServer({ tickMs: 50 });
  const opened = server.open({ binary: true, members: { participants: capacity, observers: 4 }, graceSeconds: 15 });
  const options = (more: Partial<ConnectOptions> = {}): ConnectOptions => ({
    link: opened.link,
    WebSocket: server.WebSocket,
    name: 'Member',
    ...more,
  });
  return {
    server,
    opened,
    sockets: server.sockets,
    options,
    /** The space closes, as its owner closing it. */
    close: () => server.close(opened.space),
    stop: () => server.stop(),
  };
}

export type Dot = { x: number; y: number; hp: number };

/**
 * An app of dots for the snapshot and predict modes: each member is entity p<n>, an input { dx, dy } moves it by dx
 * and dy units a second. Its world is plain data; calls counts the hooks sync() called.
 */
export function dots(o: { stepping?: boolean } = {}) {
  type Input = { dx: number; dy: number } | null;
  const world = new Map<number, Dot & { input: Input }>([[1, { x: 0, y: 0, hp: 3, input: null }]]);
  const calls: Record<string, number> = {};
  const count = (name: string) => {
    calls[name] = (calls[name] ?? 0) + 1;
  };
  const app: { me: number; simulating: boolean; local: Input; extra: Record<string, unknown> } = {
    me: 1,
    simulating: true,
    local: { dx: 0, dy: 0 },
    extra: {},
  };
  const hooks: Hooks = {
    me(id) {
      count('me');
      app.me = id;
    },
    join(id) {
      count('join');
      if (!world.has(id)) world.set(id, { x: 0, y: 0, hp: 3, input: null });
    },
    leave(id) {
      count('leave');
      world.delete(id);
    },
    simulate(on) {
      count('simulate');
      app.simulating = on;
    },
    snapshot() {
      count('snapshot');
      const out: Record<string, unknown> = { ...app.extra };
      for (const [id, p] of world) out['p' + id] = { x: p.x, y: p.y, hp: p.hp };
      return out;
    },
    restore(state) {
      count('restore');
      const s = state as Record<string, Dot>,
        inputs = new Map([...world].map(([id, p]) => [id, p.input]));
      world.clear();
      for (const [k, d] of Object.entries(s)) {
        if (k.startsWith('p')) world.set(Number(k.slice(1)), { ...d, input: inputs.get(Number(k.slice(1))) ?? null });
      }
    },
    input() {
      count('input');
      return app.local;
    },
    control(id, input) {
      count('control');
      const p = world.get(id);
      if (p) p.input = input as Input;
    },
    predict(input, dt) {
      count('predict');
      const p = world.get(app.me),
        i = input as Input;
      if (p && i) {
        p.x += i.dx * dt;
        p.y += i.dy * dt;
      }
    },
  };
  if (o.stepping !== false) {
    hooks.step = (dt) => {
      count('step');
      for (const p of world.values()) {
        if (p.input) {
          p.x += p.input.dx * dt;
          p.y += p.input.dy * dt;
        }
      }
    };
  }
  return Object.assign(app, { world, calls, hooks });
}

/** Positions to compare, rounded so floating steps compare equal. */
export function positions(world: Map<number, Dot>) {
  return Object.fromEntries(
    [...world].map(([id, p]) => [id, [Math.round(p.x * 100) / 100, Math.round(p.y * 100) / 100]]),
  );
}

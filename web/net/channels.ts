/**
 * Named channels: an app names its messages, and every member maps the names to binary channels in the order they
 * are declared, so nobody picks channel numbers by hand.
 *
 *   const ch = channels(net, ['shot', 'chat'], { first: 16 });   // shot is channel 16, chat 17
 *   ch.on('shot', (value, from) => boom(value));
 *   ch.send('shot', { x, y });                                   // reliable, to everyone else
 */
import type { Reader } from './codec.ts';
import { report } from './env.ts';
import type { Connection } from './connection.ts';
import { pack, type Codec } from './pack.ts';
import { ALL, MAX_CHANNEL } from './protocol.ts';

export type ChannelListener = (value: unknown, from: number, reliable: boolean) => void;

export interface Channels<N extends string = string> {
  /** Each name's channel. */
  readonly types: Readonly<Record<N, number>>;
  /** Reliable and ordered. to: ALL (the default), LEADER or a member. */
  send(name: N, value?: unknown, to?: number): void;
  /** Unreliable, latest wins. */
  stream(name: N, value?: unknown, to?: number): void;
  on(name: N, fn: ChannelListener): this;
  off(name: N, fn: ChannelListener): this;
  /** Stops listening on the connection. */
  close(): void;
}

export interface ChannelOptions {
  /** The first name's channel; the others follow it. Default 0 (sync() gives its apps 16 and up). */
  readonly first?: number;
  /** How values are written. Default pack (binary); json for JSON text. */
  readonly codec?: Codec;
}

export function channels<N extends string>(
  net: Connection,
  names: readonly N[],
  options: ChannelOptions = {},
): Channels<N> {
  const first = options.first ?? 0,
    codec = options.codec ?? pack;
  if (new Set(names).size !== names.length) throw new RangeError('@skalet/net: channel names must differ');
  if (!Number.isInteger(first) || first < 0 || first + names.length - 1 > MAX_CHANNEL) {
    throw new RangeError(
      '@skalet/net: these names take channels ' + first + ' to ' + (first + names.length - 1) + ', past ' + MAX_CHANNEL,
    );
  }
  const types = Object.create(null) as Record<N, number>;
  // Replaced on every change, so a listener may remove itself while it runs.
  const listeners: (readonly ChannelListener[])[] = names.map(() => []);
  names.forEach((name, i) => {
    types[name] = first + i;
  });
  const index = (name: N): number => {
    const t = types[name];
    if (t === undefined) throw new RangeError('@skalet/net: no channel ' + String(name));
    return t;
  };
  const out = (name: N, value: unknown, to: number, reliable: boolean): void => {
    const w = net.begin();
    codec.write(w, value);
    if (reliable) net.send(to, index(name), w);
    else net.stream(to, index(name), w);
  };
  const onMessage = (from: number, type: number, r: Reader, reliable: boolean): void => {
    const list = listeners[type - first];
    if (!list?.length) return;
    const value = codec.read(r);
    for (const fn of list) {
      try {
        fn(value, from, reliable);
      } catch (error) {
        report(error);
      }
    }
  };
  net.on('message', onMessage);
  const ch: Channels<N> = {
    types,
    send: (name, value, to = ALL) => out(name, value, to, true),
    stream: (name, value, to = ALL) => out(name, value, to, false),
    on(name, fn) {
      const i = index(name) - first;
      listeners[i] = [...listeners[i]!, fn];
      return ch;
    },
    off(name, fn) {
      const i = index(name) - first;
      listeners[i] = listeners[i]!.filter((f) => f !== fn);
      return ch;
    },
    close: () => {
      net.off('message', onMessage);
    },
  };
  return ch;
}

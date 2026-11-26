// spaces.bridge(frame, space): a parent page that hosts content in a sandboxed (opaque-origin) frame shares its space
// with that frame over a MessageChannel. The frame asks first, and its handshake brings the port; the parent takes a
// handshake only from that frame's window, then talks over the port alone, so nothing reaches another document. The
// frame gets the space's members, state and messages, never an invite, a ticket or a resume token.
//
//   frame → parent window   { 'skalet.spaces': 'hello', version: 1, doc }, with the port
//   parent → frame window   { 'skalet.spaces': 'ready' }: a frame that asked before the parent listened asks again
//   parent → frame port     welcome, state, members, leader, message, rejected, closed, status, binary, reply, end
//   frame → parent port     act, send, binary (one task's messages), flush, call (resync, time, leave)
import { env, type MessageEventLike, type PortLike, type WindowLike } from './env.ts';
import { record, SpaceError } from './rpc.ts';
import type { BinaryTo, Space, To } from './types.ts';

/** The tag of the bridge's window messages, and its version. */
export const BRIDGE = { key: 'skalet.spaces', version: 1 } as const;

/** An iframe element, as the bridge sees one. */
export interface FrameLike {
  readonly contentWindow: WindowLike | null;
  readonly src?: string;
  getAttribute?(name: string): string | null;
}

/** What a frame is told of the space when it connects: everything but secrets, which the space doesn't show. */
function describe(space: Space): Record<string, unknown> {
  return {
    id: space.id,
    member: space.member,
    members: space.members,
    state: space.state,
    leader: space.leader,
    rules: space.rules,
    local: space.local,
    status: space.status,
    features: space.features,
    limits: space.limits,
    binary: space.binary !== undefined,
  };
}

/**
 * Where the frame's documents are: the origin a handshake must come from (null: any, for an address the parent
 * can't place), and the target for the parent's own window message.
 */
function origins(frame: FrameLike): { expect: string | null; target: string } {
  const sandbox = frame.getAttribute?.('sandbox');
  if (typeof sandbox === 'string' && !sandbox.split(/\s+/).includes('allow-same-origin')) {
    return { expect: 'null', target: '*' }; // an opaque origin has no name to post to
  }
  try {
    const url = new URL(frame.src ?? '', env.location()?.href);
    if (url.protocol === 'http:' || url.protocol === 'https:') return { expect: url.origin, target: url.origin };
  } catch {
    // no address to go by
  }
  return { expect: null, target: '*' };
}

export function bridge(frame: FrameLike, space: Space): () => void {
  const win = env.window();
  if (!win?.addEventListener || !win.removeEventListener) {
    throw new Error('Spaces: bridge() needs a page with a window.');
  }
  let port: PortLike | null = null,
    doc = '',
    on = true;
  const post = (message: Record<string, unknown>): void => {
    // oxlint-disable-next-line unicorn/require-post-message-target-origin -- a MessagePort has no target origin
    port?.postMessage(message);
  };
  const unsubscribe = [
    space.on('state', (state, update) => post({ t: 'state', state, update })),
    space.on('members', (members) => post({ t: 'members', members })),
    space.on('leader', (leader) => post({ t: 'leader', leader })),
    space.on('message', (from, channel, data) => post({ t: 'message', from, channel, data })),
    space.on('rejected', (rejection) => post({ t: 'rejected', rejection })),
    space.on('status', (status) => post({ t: 'status', status })),
    space.on('closed', (closed) => post({ t: 'closed', closed })),
  ];
  if (space.binary) {
    unsubscribe.push(
      // A view of a received frame would clone the whole frame: the message's own bytes go.
      space.binary.on('message', (from, channel, bytes, reliable) =>
        post({ t: 'binary', from, channel, bytes: bytes.slice(), reliable }),
      ),
    );
  }

  const reply = (id: number, call: Promise<unknown>): void => {
    call.then(
      (value) => post({ t: 'reply', id, value: value ?? null }),
      (error: unknown) =>
        post({
          t: 'reply',
          id,
          error: {
            code: error instanceof SpaceError ? error.code : 'error',
            message: error instanceof Error ? error.message : 'Spaces: that failed.',
          },
        }),
    );
  };

  // One binary message from the frame, into the space's lane, which sends what one task brings as one frame.
  const binary = (b: Record<string, unknown> | null): void => {
    const lane = space.binary;
    if (!lane || !b || !(b.bytes instanceof Uint8Array)) return;
    try {
      if (b.reliable === true) lane.send(b.to as BinaryTo, b.channel as number, b.bytes);
      else lane.stream(b.to as BinaryTo, b.channel as number, b.bytes);
    } catch {
      // not a valid message
    }
  };

  // What the frame asks for. The frame checks the same before it sends, so anything that throws here was sent by a
  // frame that didn't: it is dropped.
  const handle = (data: unknown): void => {
    const m = record(data);
    if (!m) return;
    try {
      if (m.t === 'act') space.act(m.action);
      else if (m.t === 'send') space.send(m.to as To, m.channel as number, m.data);
      else if (m.t === 'binary' && Array.isArray(m.messages)) {
        for (const item of m.messages as unknown[]) binary(record(item));
      } else if (m.t === 'flush') space.binary?.flush();
      else if (m.t === 'call' && typeof m.id === 'number') {
        if (m.method === 'resync') reply(m.id, space.resync());
        else if (m.method === 'time') reply(m.id, space.time());
        else if (m.method === 'leave') reply(m.id, space.leave());
      }
    } catch {
      // not a valid request
    }
  };

  const { expect, target } = origins(frame);
  const onMessage = (event: MessageEventLike): void => {
    if (!on || !frame.contentWindow || event.source !== frame.contentWindow) return;
    if (expect !== null && event.origin !== expect) return;
    const m = record(event.data),
      next = event.ports[0];
    if (!m || m[BRIDGE.key] !== 'hello' || m.version !== BRIDGE.version || !next) return;
    const id = typeof m.doc === 'string' ? m.doc : '';
    if (port && id && id === doc) {
      next.close(); // the same document asking again: it keeps the port it has
      return;
    }
    // A new document in the frame (the window outlives navigation): the port is its own.
    port?.close();
    port = next;
    doc = id;
    next.onmessage = (e) => {
      if (port === next) handle(e.data);
    };
    post({ t: 'welcome', space: describe(space) });
  };
  win.addEventListener('message', onMessage);
  frame.contentWindow?.postMessage({ [BRIDGE.key]: 'ready' }, target);

  return () => {
    if (!on) return;
    on = false;
    for (const off of unsubscribe) off();
    win.removeEventListener?.('message', onMessage);
    post({ t: 'end' });
    port?.close();
    port = null;
  };
}

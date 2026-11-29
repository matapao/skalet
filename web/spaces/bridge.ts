// spaces.bridge(frame, space): a parent page that hosts content in a sandboxed (opaque-origin) frame shares its space
// with that frame over a MessageChannel. The frame asks first, and its handshake brings the port; the parent takes a
// handshake only from that frame's window, then talks over the port alone, so nothing reaches another document. The
// frame gets the space's members, state and messages, never an invite, a ticket or a resume token.
//
// The parent keeps the place. What comes while no frame is in (before its first handshake, and after its page left)
// waits for the frame's next page, which gets it after the welcome, as Skalet sends a member what waited for it after
// its state. A framed leave() ends the frame's view alone: onLeave tells the parent, which decides itself whether to
// leave.
//
//   frame → parent window   { 'skalet.spaces': 'hello', version: 1, doc }, with the port
//   parent → frame window   { 'skalet.spaces': 'ready' }: a frame that asked before the parent listened asks again
//   parent → frame port     welcome, state, members, leader, message, rejected, closed, status, binary, reply, end
//   frame → parent port     act, send, binary (one task's messages), flush, call (resync, time, leave)
import { env, type MessageEventLike, type PortLike, type WindowLike } from './env.ts';
import { record, SpaceError } from './rpc.ts';
import type { BinaryTo, BridgeOptions, Space, To } from './types.ts';

/** The tag of the bridge's window messages, and its version. */
export const BRIDGE = { key: 'skalet.spaces', version: 1 } as const;

/**
 * What waits for a frame that isn't in: at most this many messages, the oldest going first, and of them this many
 * binary bytes, the oldest binary message going first. The welcome brings the state, members and leader as they are
 * by then, and unreliable binary messages aren't kept, as a lane drops them where its link is down.
 */
const HOLD = { messages: 1024, bytes: 4 << 20 } as const;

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

export function bridge(frame: FrameLike, space: Space, options: BridgeOptions = {}): () => void {
  const win = env.window();
  if (!win?.addEventListener || !win.removeEventListener) {
    throw new Error('Spaces: bridge() needs a page with a window.');
  }
  let port: PortLike | null = null,
    doc = '',
    on = true;
  const post = (message: Record<string, unknown>): void => {
    // A MessagePort has no target origin.
    port?.postMessage(message);
  };
  // What waits for the frame, and how many binary bytes of it.
  let held: { message: Record<string, unknown>; bytes: number }[] = [],
    heldBytes = 0;
  const keep = (message: Record<string, unknown>, bytes = 0): void => {
    if (port) return post(message);
    held.push({ message, bytes });
    heldBytes += bytes;
    while (held.length > HOLD.messages) heldBytes -= held.shift()?.bytes ?? 0;
    while (heldBytes > HOLD.bytes) {
      const oldest = held.findIndex((h) => h.bytes > 0); // past the bytes, the oldest binary message goes
      heldBytes -= held.splice(oldest, 1)[0]?.bytes ?? 0;
    }
  };
  const unsubscribe = [
    space.on('state', (state, update) => post({ t: 'state', state, update })),
    space.on('members', (members) => post({ t: 'members', members })),
    space.on('leader', (leader) => post({ t: 'leader', leader })),
    space.on('message', (from, channel, data) => keep({ t: 'message', from, channel, data })),
    space.on('rejected', (rejection) => keep({ t: 'rejected', rejection })),
    space.on('status', (status) => post({ t: 'status', status })),
    space.on('closed', (closed) => keep({ t: 'closed', closed })),
  ];
  if (space.binary) {
    unsubscribe.push(
      // A view of a received frame would clone the whole frame: the message's own bytes go.
      space.binary.on('message', (from, channel, bytes, reliable) => {
        const message = { t: 'binary', from, channel, bytes: bytes.slice(), reliable };
        if (reliable) keep(message, bytes.length);
        else post(message);
      }),
    );
  }

  // The frame's page left: its port goes, and what comes waits for its next page.
  const detach = (): void => {
    port?.close();
    port = null;
    doc = '';
  };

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
        else if (m.method === 'leave') {
          post({ t: 'reply', id: m.id, value: null }); // for a frame that waits for it
          detach();
          options.onLeave?.();
        }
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
    for (const { message } of held) post(message);
    held = [];
    heldBytes = 0;
  };
  win.addEventListener('message', onMessage);
  frame.contentWindow?.postMessage({ [BRIDGE.key]: 'ready' }, target);

  return () => {
    if (!on) return;
    on = false;
    for (const off of unsubscribe) off();
    win.removeEventListener?.('message', onMessage);
    post({ t: 'end' });
    detach();
    held = [];
  };
}

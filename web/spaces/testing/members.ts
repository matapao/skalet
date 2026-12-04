// For the contract scenarios (scenarios.ts): a scenario's member as the browser runner holds it, a space the Spaces
// client joined and what it emitted (its latest state, ack, members and leader; the messages, binary messages and
// rejections not yet expected; why it ended). Its sockets are the browser's own, watched: the runner reads how each
// closed, drops the link as a network does, and keeps the client from reconnecting while the scenario holds the
// member away.
import { setEnvironment, type WebSocketConstructor, type WebSocketLike } from '../env.ts';
import type { BinaryFrom, ClosedReason, From, Json, Member as SpaceMember, Rejection, Space } from '../types.ts';

interface Heard {
  readonly from: From;
  readonly channel: number;
  readonly data: Json;
}

interface HeardBytes {
  readonly from: BinaryFrom;
  readonly channel: number;
  readonly bytes: Uint8Array;
  readonly reliable: boolean;
}

/** What the page's spaces call when the network may be back: the runner calls them on resume. */
const wakers = new Set<() => void>();
/**
 * How long a member that is back may take to reconnect: woken, its client tries at once, and the hello and the full
 * state behind it take a round trip or two on loopback; 5 s leaves room for a slow test machine.
 */
const BACK_MS = 5000;
/** How often a member that is back wakes its space: a wake while an attempt is under way does nothing. */
const WAKE_MS = 20;

/** Lets the spaces on this page be woken: they retry at once instead of at their next attempt. */
export function wakeable(): () => void {
  return setEnvironment({
    wake: (fn) => {
      wakers.add(fn);
      return () => wakers.delete(fn);
    },
  });
}

/** A socket that never connects, as for a page whose network is gone. */
function unreachable(): WebSocketLike {
  const socket: WebSocketLike = {
    binaryType: 'arraybuffer',
    readyState: 3,
    bufferedAmount: 0,
    protocol: '',
    onopen: null,
    onmessage: null,
    onclose: null,
    onerror: null,
    send() {},
    close() {},
  };
  setTimeout(() => {
    socket.onerror?.({});
    socket.onclose?.({ code: 1006, reason: '' });
  }, 0);
  return socket;
}

/** The WebSocket class a member's space connects with: the browser's, watched, or none while the member is away. */
function watched(member: Member): WebSocketConstructor {
  return function connect(url: string, protocols?: string | string[]) {
    if (member.blocked) return unreachable();
    const socket = new WebSocket(url, protocols);
    member.socket = socket;
    socket.addEventListener('close', (event) => member.closes.push(event.code));
    return socket;
  } as unknown as WebSocketConstructor;
}

export class Member {
  space: Space | null = null;
  state: Json | undefined = undefined;
  ack = 0;
  members: readonly SpaceMember[] = [];
  leader: number | null = null;
  readonly messages: Heard[] = [];
  readonly binaries: HeardBytes[] = [];
  readonly rejected: Rejection[] = [];
  /** How each of its sockets closed, in order. */
  readonly closes: number[] = [];
  /** Why the space ended for this member, once it has. */
  ended: ClosedReason | null = null;
  /** While true, the member's network is gone. */
  blocked = false;
  socket: WebSocket | null = null;
  readonly WebSocket: WebSocketConstructor;

  readonly key: string;

  constructor(key: string) {
    this.key = key;
    this.WebSocket = watched(this);
  }

  /** The space it joined: from now on, what the space emits is kept. */
  attach(space: Space): void {
    this.space = space;
    this.state = space.state;
    this.members = space.members;
    this.leader = space.leader;
    space.on('state', (state, update) => {
      this.state = state;
      this.ack = update.ack;
    });
    space.on('members', (members) => {
      this.members = members;
    });
    space.on('leader', (leader) => {
      this.leader = leader;
    });
    space.on('message', (from, channel, data) => this.messages.push({ from, channel, data }));
    space.on('rejected', (rejection) => this.rejected.push(rejection));
    space.on('closed', (closed) => {
      this.ended = closed.reason;
    });
    space.binary?.on('message', (from, channel, bytes, reliable) =>
      this.binaries.push({ from, channel, bytes: bytes.slice(), reliable }),
    );
  }

  get joined(): Space {
    if (!this.space) throw new Error(this.key + ' has not joined');
    return this.space;
  }

  /** The link drops: its socket closes without a leave, and the member stays away until resume(). */
  drop(): void {
    if (!this.socket) throw new Error(this.key + ' has no link to drop');
    this.blocked = true;
    this.socket.close(4000, 'dropped');
  }

  /** Its network is back: the client reconnects with its resume token, and this waits until it has. */
  async resume(): Promise<void> {
    this.blocked = false;
    const deadline = performance.now() + BACK_MS;
    while (this.joined.status !== 'connected') {
      if (performance.now() > deadline) throw new Error(this.key + ' never came back');
      for (const wake of wakers) wake();
      await new Promise((done) => setTimeout(done, WAKE_MS));
    }
  }

  describe(): string {
    return (
      this.key +
      ' heard: state ' +
      JSON.stringify(this.state) +
      ', ack ' +
      this.ack +
      ', members ' +
      JSON.stringify(this.members) +
      ', leader ' +
      this.leader +
      ', messages ' +
      JSON.stringify(this.messages) +
      ', ' +
      this.binaries.length +
      ' binary, rejected ' +
      JSON.stringify(this.rejected) +
      ', closes ' +
      JSON.stringify(this.closes)
    );
  }
}

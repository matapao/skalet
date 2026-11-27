// For the contract tests: a scenario's member as the SDK runner holds it, a space the SDK joined and what it emitted
// (its latest state, ack, members and leader; the messages, binary messages and rejections not yet expected). Its
// sockets are watched: the runner reads how each closed, drops the link as a network does, and keeps the SDK from
// reconnecting while the scenario holds the member away.
import { setEnvironment } from '../../web/spaces/env.ts';
import type {
  BinaryFrom,
  From,
  Json,
  Member as SpaceMember,
  Rejection,
  Space,
  WebSocketConstructor,
  WebSocketLike,
} from '../../web/spaces/index.ts';

export interface Heard {
  readonly from: From;
  readonly channel: number;
  readonly data: Json;
}

export interface HeardBytes {
  readonly from: BinaryFrom;
  readonly channel: number;
  readonly bytes: Uint8Array;
  readonly reliable: boolean;
}

/** What the SDK's spaces call on a page that may have its network back: the runner calls them on resume. */
const wakers = new Set<() => void>();

/** Lets the SDK's spaces in this process be woken: they retry at once instead of at their next attempt. */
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

/** The WebSocket class a member's space connects with: Node's own, watched, or none while the member is blocked. */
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
    this.blocked = true;
    this.socket?.close(4000, 'dropped');
  }

  /** Its network is back: the SDK reconnects with its resume token, and this waits until it has. */
  async resume(): Promise<void> {
    this.blocked = false;
    const deadline = performance.now() + 5000;
    while (this.joined.status !== 'connected') {
      if (performance.now() > deadline) throw new Error(this.key + ' never came back');
      for (const wake of wakers) wake();
      await new Promise((done) => setTimeout(done, 20));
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

// A space in the page, with no network: what join() gives when the address names no space. It has one member (n 1,
// a participant, the leader); its rules are none or shared-state-v1, run here in TypeScript; and it loops back: what
// goes to the leader or to member 1 comes back from 1, and 'all' reaches nobody, on both lanes. Everything it emits
// comes a moment later, as from Skalet, and a state on the next tick.
import { asJson, checkChannel, checkName, checkTo, jsonText, utf8Length } from './checks.ts';
import { Emitter } from './emitter.ts';
import { env, randomHex } from './env.ts';
import { Lane, messages, type LaneSink } from './lane.ts';
import { DEFAULT_LIMITS, DEFAULT_NAME, FEATURE, PEER, SHARED_STATE } from './protocol.ts';
import { actMessage, sendMessage, SpaceError } from './rpc.ts';
import { SharedState, stateChars } from './shared-state.ts';
import type {
  Handover,
  JoinOptions,
  Json,
  Limits,
  Member,
  MemberInfo,
  Snapshot,
  Space,
  SpaceEvents,
  SpaceTime,
  Status,
  To,
} from './types.ts';

const ME = 1;
/** Why a local space refuses its rules: out here SHARED_STATE is a string, which the check below narrows away. */
const RULES_REFUSED = `Spaces: a local space's rules are null or '${SHARED_STATE}'.`;
/** What Skalet answers an act in a space without rules. */
const NO_RULES = 'This space has no rules to act on.';

export class LocalSpace implements Space {
  readonly id = randomHex(6);
  readonly local = true;
  readonly member: MemberInfo;
  readonly members: readonly Member[];
  state: Json;
  readonly leader = ME;
  readonly rules: { readonly id: string | null };
  status: Status = 'connected';
  readonly features: readonly string[] = [FEATURE.members, FEATURE.state, FEATURE.bin, FEATURE.leader, FEATURE.time];
  readonly limits: Limits = DEFAULT_LIMITS;
  readonly binary: Lane;

  readonly #events = new Emitter<SpaceEvents>();
  readonly #shared: SharedState | null;
  #seq = 0;
  #ack = 0;
  #tick = 0;
  #publishing = false;
  #ended = false;

  constructor(options: JoinOptions) {
    const rules = options.rules ?? null;
    if (rules !== null && rules !== SHARED_STATE) {
      throw new RangeError(RULES_REFUSED);
    }
    const chars = stateChars(options.stateChars);
    const name = checkName(options.name ?? DEFAULT_NAME);
    this.member = { id: crypto.randomUUID(), n: ME, name, role: 'participant', kind: 'person' };
    this.members = [{ ...this.member, connected: true, away: false }];
    this.rules = { id: rules };
    this.#shared = rules ? new SharedState(chars) : null;
    this.#shared?.join(this.member.id);
    this.state = this.#shared ? this.#shared.snapshot() : null;
    this.binary = new Lane(this.#loopback());
  }

  on<K extends keyof SpaceEvents>(event: K, listener: SpaceEvents[K]): () => void {
    return this.#events.on(event, listener);
  }

  act(action: unknown): void {
    const text = jsonText(action),
      seq = this.#seq + 1;
    this.#fits(actMessage(seq, text));
    if (this.#ended) return;
    this.#seq = seq;
    const value = JSON.parse(text) as Json;
    queueMicrotask(() => {
      if (this.#ended) return;
      const shared = this.#shared;
      if (!shared) {
        this.#events.emit('rejected', { seq, code: 'forbidden', message: NO_RULES, action: value });
        return;
      }
      this.#ack = seq;
      const why = shared.act(this.member.id, value);
      if (!why) {
        this.#publishSoon();
        return;
      }
      // As Skalet does: the refusal, then the state as it stands.
      this.#events.emit('rejected', { seq, code: 'invalid-action', message: why, action: value });
      this.#events.emit('state', this.state, { tick: this.#tick, ack: this.#ack });
    });
  }

  send(to: To, channel: number, data: unknown): void {
    const target = checkTo(to),
      ch = checkChannel(channel),
      text = jsonText(data);
    this.#fits(sendMessage(target, ch, text));
    if (this.#ended || (target !== 'leader' && target !== ME)) return;
    queueMicrotask(() => {
      if (!this.#ended) this.#events.emit('message', ME, ch, JSON.parse(text) as Json);
    });
  }

  resync(): Promise<Snapshot> {
    if (this.#ended) return Promise.reject(new SpaceError('ended', 'Spaces: this space has ended.'));
    const snapshot = { tick: this.#tick, ack: this.#ack, members: this.members, state: asJson(this.state) };
    queueMicrotask(() => {
      if (!this.#ended) this.#events.emit('state', this.state, { tick: this.#tick, ack: this.#ack });
    });
    return Promise.resolve(snapshot);
  }

  time(): Promise<SpaceTime> {
    if (this.#ended) return Promise.reject(new SpaceError('ended', 'Spaces: this space has ended.'));
    return Promise.resolve({ time: env.now(), rtt: 0 });
  }

  handover(): Promise<Handover> {
    return Promise.reject(new SpaceError('unsupported', 'Spaces: a space on this page alone hands nothing over.'));
  }

  proof(): Promise<string> {
    return Promise.reject(new SpaceError('unsupported', 'Spaces: a space on this page alone proves nothing.'));
  }

  leave(): Promise<void> {
    if (!this.#ended) {
      this.#ended = true;
      this.binary.end();
      this.status = 'disconnected';
      this.#events.emit('status', 'disconnected');
      this.#events.emit('closed', { reason: 'left', message: 'This member left.', code: 0 });
      this.#events.clear();
    }
    return Promise.resolve();
  }

  #fits(message: string): void {
    const size = utf8Length(message);
    if (size > this.limits.jsonBytes) {
      throw new RangeError('Spaces: ' + size + ' bytes is over the space limit of ' + this.limits.jsonBytes + '.');
    }
  }

  /** shared-state-v1 publishes on the next tick: acts in one task make one state. */
  #publishSoon(): void {
    if (this.#publishing) return;
    this.#publishing = true;
    setTimeout(() => {
      this.#publishing = false;
      if (this.#ended || !this.#shared?.tick()) return;
      this.#tick++;
      this.state = this.#shared.snapshot();
      this.#events.emit('state', this.state, { tick: this.#tick, ack: this.#ack });
    }, 0);
  }

  /** The binary lane's loopback: messages to the leader or to 1 come back from 1. */
  #loopback(): LaneSink {
    return {
      online: () => !this.#ended,
      buffered: () => 0,
      maxPayload: () => this.limits.binaryBytes,
      frame: (frame) => {
        // Each message to the leader or to 1, whole, with its peer byte now the sender's: 1.
        const back: [number, number][] = [];
        let size = 1;
        for (const m of messages(frame, 1, frame.length)) {
          if (m.peer !== PEER.leader && m.peer !== ME) continue;
          const head = m.start - lengthBytes(m.end - m.start, m.unreliable) - 2;
          back.push([head, m.end]);
          size += m.end - head;
        }
        if (!back.length) return;
        const out = new Uint8Array(size);
        let at = 1;
        for (const [head, end] of back) {
          out.set(frame.subarray(head, end), at);
          out[at + 1] = ME;
          at += end - head;
        }
        queueMicrotask(() => {
          if (!this.#ended) this.binary.receive(out);
        });
      },
      hold: () => false,
    };
  }
}

/** How many bytes a message's lenflags takes. */
function lengthBytes(len: number, unreliable: boolean): number {
  let v = len * 2 + (unreliable ? 1 : 0),
    n = 1;
  while (v >= 128) {
    v = Math.floor(v / 128);
    n++;
  }
  return n;
}

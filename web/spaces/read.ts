// Reads what Skalet (or a parent page, over the bridge) sends about members, limits and the hello's result, keeping
// only well-formed values: a space never trusts the shape of what arrives.
import { isMemberNumber } from './checks.ts';
import { DEFAULT_LIMITS, PROTOCOL } from './protocol.ts';
import { record } from './rpc.ts';
import type { Limits, Member, MemberInfo } from './types.ts';

/** A whole number of 0 or more, or null. */
export function whole(value: unknown): number | null {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? value : null;
}

export function readMemberInfo(value: unknown): MemberInfo | null {
  const m = record(value);
  if (!m || typeof m.id !== 'string' || !isMemberNumber(m.n) || typeof m.name !== 'string') return null;
  if (m.role !== 'participant' && m.role !== 'observer') return null;
  const kind = m.kind === 'agent' ? 'agent' : 'person';
  return { id: m.id, n: m.n, name: m.name, role: m.role, kind };
}

function readMember(value: unknown): Member | null {
  const info = readMemberInfo(value),
    m = record(value);
  if (!info || !m) return null;
  return { ...info, connected: m.connected === true, away: m.away === true };
}

/** A members list, or null when it is not one. */
export function readMembers(value: unknown): readonly Member[] | null {
  if (!Array.isArray(value)) return null;
  const out: Member[] = [];
  for (const item of value as unknown[]) {
    const member = readMember(item);
    if (member) out.push(member);
  }
  return out;
}

export function readLimits(value: unknown): Limits {
  const l = record(value);
  const pick = (name: keyof Limits): number => {
    const v = l?.[name];
    return typeof v === 'number' && v > 0 ? v : DEFAULT_LIMITS[name];
  };
  return {
    jsonBytes: pick('jsonBytes'),
    binaryBytes: pick('binaryBytes'),
    messagesPerSecond: pick('messagesPerSecond'),
  };
}

/** A space's rules: {id} as a hello's result has them, or the id alone as a space's summary does. */
export function readRules(value: unknown): { readonly id: string | null } {
  const id = typeof value === 'string' ? value : record(value)?.id;
  return { id: typeof id === 'string' ? id : null };
}

export interface Hello {
  readonly features: readonly string[];
  readonly member: MemberInfo;
  readonly resume: string;
  readonly ack: number;
  readonly leader: number | null;
  readonly rules: { readonly id: string | null };
  readonly limits: Limits;
  readonly time: number;
}

/** The hello's result, or null when it isn't one this client can use. */
export function readHello(value: unknown): Hello | null {
  const r = record(value);
  if (!r || r.protocol !== PROTOCOL) return null;
  const member = readMemberInfo(r.member),
    ack = whole(r.ack);
  if (!member || typeof r.resume !== 'string' || !r.resume || ack === null || !Array.isArray(r.features)) return null;
  return {
    features: (r.features as unknown[]).filter((f): f is string => typeof f === 'string'),
    member,
    resume: r.resume,
    ack,
    leader: isMemberNumber(r.leader) ? r.leader : null,
    rules: readRules(r.rules),
    limits: readLimits(r.limits),
    time: typeof r.time === 'number' && Number.isFinite(r.time) ? r.time : Date.now(),
  };
}

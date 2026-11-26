/** members(net): the numbers of everyone in the space, in order: the other members, and this one once it is in. */
import type { Connection } from './connection.ts';
import { RULES } from './protocol.ts';

export function members(net: Connection): number[] {
  const out: number[] = [];
  for (const id of net.peers.keys()) if (id !== RULES) out.push(id);
  if (net.id !== 0) out.push(net.id);
  return out.sort((a, b) => a - b);
}

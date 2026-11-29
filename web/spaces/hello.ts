// The hello a network space opens each connection with: the credential (this page's resume token, else the link's
// ticket, else its invite with a name and role), the features asked for, the client, and what rules to expect.
import { checkName, checkRole } from './checks.ts';
import type { Link } from './link.ts';
import { CLIENT, DEFAULT_NAME, FEATURE, PROTOCOL } from './protocol.ts';
import type { JoinOptions } from './types.ts';

export type Credential =
  | { readonly resume: string }
  | { readonly ticket: string }
  | { readonly invite: string; readonly name: string; readonly role: 'participant' | 'observer' };

/** Asked for on every connection; bin.v1 too with binary, and whatever the page adds. */
const ASKED = [FEATURE.members, FEATURE.state, FEATURE.leader, FEATURE.time, FEATURE.handover, FEATURE.proof];

/** The link's own credential: its ticket, else its invite; null when it has neither. */
export function linkCredential(link: Link, o: JoinOptions): Credential | null {
  if (link.ticket) return { ticket: link.ticket };
  if (!link.invite) return null;
  return { invite: link.invite, name: checkName(o.name ?? DEFAULT_NAME), role: checkRole(o.role ?? 'participant') };
}

/** space.hello's params. */
export function helloParams(space: string, credential: Credential, o: JoinOptions): Record<string, unknown> {
  const features = [...new Set([...ASKED, ...(o.binary ? [FEATURE.bin] : []), ...(o.features ?? [])])];
  return {
    protocol: PROTOCOL,
    space,
    credential,
    features,
    client: { name: CLIENT.name, version: CLIENT.version },
    ...(o.expect ? { expect: { rules: o.expect.rules } } : {}),
  };
}

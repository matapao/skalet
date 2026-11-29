// A space's link and where a page connects: the link's fragment (skalet.space, skalet.invite, skalet.ticket), the
// socket on the page's own front, and the resume token a page keeps in session storage so a reload resumes.
import { env } from './env.ts';
import { PATH, SPACE_ID } from './protocol.ts';

export interface Link {
  /** The space's id; null when the address has no space in it. */
  readonly space: string | null;
  readonly invite: string | null;
  readonly ticket: string | null;
  /** The address the link was read from. */
  readonly href: string;
}

/** Reads a link from an address's fragment. Throws for a skalet.space that is not a space's id. */
export function parseLink(href: string): Link {
  const at = href.indexOf('#');
  const params = new URLSearchParams(at >= 0 ? href.slice(at + 1) : '');
  const space = params.get('skalet.space');
  if (space !== null && !SPACE_ID.test(space)) throw new RangeError('Spaces: this link has no valid space in it.');
  const text = (name: string): string | null => {
    const value = params.get(name);
    return value ? value : null;
  };
  return { space, invite: text('skalet.invite'), ticket: text('skalet.ticket'), href };
}

/** The page's own origin, for the socket and HTTP: from the page's address, else (no page) from the link's. */
function origin(link: string): { protocol: string; host: string } {
  const loc = env.location();
  if (loc && loc.host && (loc.protocol === 'http:' || loc.protocol === 'https:')) return loc;
  try {
    const url = new URL(link);
    if (url.protocol === 'http:' || url.protocol === 'https:') return url;
  } catch {
    // not an absolute address
  }
  throw new RangeError('Spaces: no page origin to connect to.');
}

export function socketUrl(link: string): string {
  const o = origin(link);
  // nosemgrep: javascript.lang.security.detect-insecure-websocket.detect-insecure-websocket -- the page's own scheme: wss from an https page, plain only from a plain page (Skalet's fronts on loopback and the LAN)
  return (o.protocol === 'https:' ? 'wss://' : 'ws://') + o.host + PATH;
}

/** An HTTP address on the page's own front; relative where there is a page, so it stays same-origin. */
export function httpUrl(path: string, link: string): string {
  if (env.location()?.host) return path;
  const o = origin(link);
  return o.protocol + '//' + o.host + path;
}

const key = (space: string): string => 'skalet.space.' + space;

/** The resume token this page holds for a space, or null. */
export function loadToken(space: string): string | null {
  try {
    return env.storage()?.getItem(key(space)) ?? null;
  } catch {
    return null;
  }
}

export function saveToken(space: string, token: string): void {
  try {
    env.storage()?.setItem(key(space), token);
  } catch {
    // full or blocked: a reload won't resume, everything else works
  }
}

export function clearToken(space: string): void {
  try {
    env.storage()?.removeItem(key(space));
  } catch {
    // blocked
  }
}

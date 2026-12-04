// spaces.open() and spaces.info(): the HTTP side, on the page's own front. open() makes a space for a listener (Skalet
// takes that from the app's own pages only) and gives its secret link; info() asks about a space with the credential
// this page holds for it, in a header and never in the address.
import { env } from './env.ts';
import { httpUrl, loadToken, parseLink } from './link.ts';
import { PATH, SPACE_ID } from './protocol.ts';
import { readMembers, readRules } from './read.ts';
import { record, SpaceError } from './rpc.ts';
import type { OpenOptions, Opened, SpaceInfo } from './types.ts';

/** The word for an HTTP status, as SpaceError's code. */
function word(status: number): string {
  if (status === 400) return 'invalid-params';
  if (status === 401 || status === 403) return 'forbidden';
  if (status === 404 || status === 410) return 'closed';
  if (status === 409) return 'full';
  if (status === 413) return 'too-big';
  if (status === 429) return 'rate';
  return 'unavailable';
}

interface Request {
  readonly method: string;
  readonly headers: Record<string, string>;
  readonly body?: string;
}

async function call(url: string, init: Request): Promise<unknown> {
  const fetch = env.fetch();
  if (!fetch) throw new SpaceError('connection', 'Spaces: this page has no fetch.');
  let response;
  try {
    response = await fetch(url, { ...init, credentials: 'same-origin' });
  } catch (error) {
    const why = error instanceof Error ? error.message : 'no answer';
    throw new SpaceError('connection', 'Spaces: Skalet could not be reached: ' + why);
  }
  const text = await response.text();
  let value: unknown = null;
  try {
    value = text ? JSON.parse(text) : null;
  } catch {
    value = null;
  }
  if (!response.ok) {
    // Skalet's error body: { error: "…" }, or { error: { message } }.
    const e = record(value)?.error,
      detail = typeof e === 'string' ? e : record(e)?.message;
    const message = typeof detail === 'string' && detail ? detail : 'Spaces: Skalet answered ' + response.status + '.';
    throw new SpaceError(word(response.status), message);
  }
  return value;
}

/** The secret the launcher's frame keeps for this tab on an owner front, which Skalet asks for with what a page there
 *  changes (as the page SDK sends it); a guest's page has none. It goes to the page's own front only. */
function frameSecret(): string | null {
  try {
    return env.storage()?.getItem('skalet-frame') ?? null;
  } catch {
    return null;
  }
}

export async function open(options: OpenOptions): Promise<Opened> {
  if (!record(options) || typeof options.listener !== 'string' || !options.listener) {
    throw new TypeError('Spaces: open() needs the listener the space is for.');
  }
  const o = options;
  const body = {
    rules: o.rules ?? null,
    listener: o.listener,
    ...(o.config !== undefined ? { config: o.config } : {}),
    ...(o.members !== undefined ? { members: o.members } : {}),
    ...(o.code !== undefined ? { code: o.code } : {}),
    ...(o.binary !== undefined ? { binary: o.binary } : {}),
    ...(o.graceSeconds !== undefined ? { graceSeconds: o.graceSeconds } : {}),
  };
  const url = httpUrl(PATH, env.location()?.href ?? ''),
    frame = url.startsWith('/') ? frameSecret() : null;
  const r = record(
    await call(url, {
      method: 'POST',
      headers: { 'content-type': 'application/json', ...(frame ? { 'x-skalet-frame': frame } : {}) },
      body: JSON.stringify(body),
    }),
  );
  if (!r || typeof r.space !== 'string' || !SPACE_ID.test(r.space) || typeof r.link !== 'string') {
    throw new SpaceError('protocol', 'Spaces: Skalet sent an answer this client cannot read.');
  }
  return { space: r.space, link: r.link, ...(typeof r.code === 'string' ? { code: r.code } : {}) };
}

export async function info(options: { readonly link?: string } = {}): Promise<SpaceInfo> {
  const link = parseLink(options.link ?? env.location()?.href ?? '');
  if (!link.space) throw new SpaceError('invalid', 'Spaces: this address names no space.');
  const credential = loadToken(link.space) ?? link.invite ?? link.ticket;
  if (!credential) throw new SpaceError('invalid', 'Spaces: this page holds no credential for that space.');
  const r = record(
    await call(httpUrl(PATH + '/' + link.space, link.href), {
      method: 'GET',
      headers: { authorization: 'Bearer ' + credential },
    }),
  );
  if (!r || typeof r.space !== 'string') {
    throw new SpaceError('protocol', 'Spaces: Skalet sent an answer this client cannot read.');
  }
  return {
    space: r.space,
    rules: readRules(r.rules),
    members: readMembers(r.members) ?? [],
    ...(typeof r.listener === 'string' ? { listener: r.listener } : {}),
    ...(typeof r.code === 'string' ? { code: r.code } : {}),
  };
}

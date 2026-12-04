// What a page asks of Skalet carries the secret its frame keeps in this origin, for this tab (the launcher's frame
// bootstrap put it there): Skalet takes no page's word by the frame's cookie alone, which the browser sends to every
// loopback port.
const FRAME = 'skalet-frame';

function frameSecret(): string | null {
  try {
    return globalThis.sessionStorage?.getItem(FRAME) ?? null;
  } catch {
    return null; // storage blocked: the request goes without it, and Skalet refuses it
  }
}

/** fetch, for Skalet's own paths on this page's front, following no redirect. */
export function hostFetch(path: string, init: RequestInit = {}): Promise<Response> {
  const headers = new Headers(init.headers);
  const secret = frameSecret();
  if (secret) headers.set('X-Skalet-Frame', secret);
  return fetch(path, { ...init, headers, redirect: 'error' });
}

/** Why Skalet refused a request, in its own words: its JSON answer's `error`, or the words it answered with; else
 *  fallback. */
export async function refusal(response: Response, fallback: string): Promise<string> {
  const text = (await response.text().catch(() => '')).trim();
  let detail: unknown = text;
  try {
    detail = Reflect.get(JSON.parse(text) as object, 'error');
  } catch {
    // Skalet says why in JSON, and some of its answers in words.
  }
  return typeof detail === 'string' && detail ? detail : fallback;
}

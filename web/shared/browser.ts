// A browser's grant lasts until Skalet restarts (owner.Browsers), as a program on this origin's port could read it
// while Skalet is away. A window opened over SSH keeps its grant in this tab alone: its port is free on this computer
// whenever the connection is down.
const KEY = 'skalet-browser-access';
const INSTALL = 'skalet-pwa-install';
type Kept = 'localStorage' | 'sessionStorage';
let memoryGrant: string | null = null;

function read(key: string, kept: Kept = 'localStorage'): string | null {
  try {
    return globalThis[kept]?.getItem(key) ?? null;
  } catch {
    return null;
  }
}
function save(key: string, value: string, kept: Kept = 'localStorage') {
  try {
    globalThis[kept]?.setItem(key, value);
  } catch {
    /* A private window can keep its grant in memory. */
  }
}

/** Browser credentials belong to this launcher's API. Never follow a redirect with them. */
export function ownerFetch(path: string, init: RequestInit = {}): Promise<Response> {
  const headers = new Headers(init.headers);
  const token = memoryGrant ?? read(KEY, 'sessionStorage') ?? read(KEY);
  if (token && path.startsWith('/api/') && !path.includes('\\')) headers.set('X-Skalet-Browser', token);
  return fetch(path, { ...init, headers, redirect: 'error' });
}
function json(body: object): RequestInit {
  return {
    method: 'POST',
    redirect: 'error',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(body),
  };
}
export async function useTicket(ticket: string, kept: Kept = 'localStorage'): Promise<boolean> {
  return accept(await fetch('/api/browser/redeem', json({ ticket })), kept);
}
async function accept(response: Response, kept: Kept = 'localStorage') {
  if (!response.ok) return false;
  const { credential } = (await response.json()) as { credential: string };
  memoryGrant = credential;
  save(KEY, credential, kept);
  return true;
}

export async function browserReady(): Promise<boolean> {
  const fragment = new URLSearchParams(location.hash.slice(1));
  const ticket = fragment.get('ticket'),
    selector = fragment.get('install');
  if (ticket || selector) history.replaceState(null, '', location.pathname + location.search);
  if (ticket) await useTicket(ticket, fragment.get('tab') === '1' ? 'sessionStorage' : 'localStorage');
  const status = async () => {
    const response = await ownerFetch('/api/browser/status');
    return response.ok
      ? ((await response.json()) as { ready: boolean; managed: boolean })
      : { ready: false, managed: false };
  };
  let state = await status();
  if (selector && !state.ready && (await accept(await fetch('/api/browser/install/redeem', json({ selector })))))
    state = await status();
  if (state.ready && state.managed && !matchMedia('(display-mode: standalone)').matches) {
    const manifest = document.querySelector<HTMLLinkElement>('link[rel=manifest]');
    if (manifest) {
      const response = await ownerFetch('/api/browser/install/prepare', json({ selector: read(INSTALL) ?? '' }));
      if (response.ok) {
        const result = (await response.json()) as { selector: string };
        save(INSTALL, result.selector);
        manifest.href = '/launcher/manifest.webmanifest?install=' + encodeURIComponent(result.selector);
      }
    }
  }
  return state.ready;
}

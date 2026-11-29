// Where a page in the desktop shell may go. The main window stays on the launcher's origin, and the apps' pages the
// launcher opens show in it, each on its own loopback origin (pages.ts), unless a window of their own is asked for.
// Child windows open on the launcher, on apps' own loopback origins (local) and on blank pages, and may go there too.
// Any other web address opens in the system browser, and every other scheme is refused.

const LOOPBACK = new Set(['127.0.0.1', 'localhost', '[::1]']);

/** What a URL is to the shell: the launcher, an app's own page on loopback, a blank page a window is opened with, the
 *  web, or other. */
export type Place = 'launcher' | 'local' | 'blank' | 'web' | 'other';

/** The launcher's origin from the address Skalet printed, if that is plain http on 127.0.0.1 with a port. */
export function launcherOrigin(address: string): string | undefined {
  const url = URL.parse(address);
  if (!url || url.protocol !== 'http:' || url.hostname !== '127.0.0.1' || !Number(url.port)) return undefined;
  if (url.username || url.password) return undefined;
  return url.origin;
}

export function place(address: string, launcher: string): Place {
  if (address === '' || address === 'about:blank') return 'blank';
  const url = URL.parse(address);
  if (!url) return 'other';
  if (url.origin === launcher) return 'launcher';
  if (url.protocol === 'http:' && LOOPBACK.has(url.hostname) && url.port) return 'local';
  return url.protocol === 'http:' || url.protocol === 'https:' ? 'web' : 'other';
}

/** Whether a window may navigate there: the main window only within the launcher's origin, a child window also to an
 *  app's own loopback origin or a blank page. */
export function mayNavigate(where: Place, mainWindow: boolean): boolean {
  return where === 'launcher' || (!mainWindow && (where === 'local' || where === 'blank'));
}

/** Whether window.open may open a child window there (with the same hardening as the main window). */
export function mayOpen(where: Place): boolean {
  return where === 'launcher' || where === 'local' || where === 'blank';
}

/** What window.open does with an address: shows an app's page the launcher opens in the main window ('page'), unless a
 *  window of its own is asked for, as shift-click asks ('new-window'); opens a child window there, where one may open;
 *  opens the web in the system browser; and opens nothing else. */
export type Opening = 'page' | 'window' | 'browser' | 'nowhere';

export function opening(where: Place, fromLauncher: boolean, disposition: string): Opening {
  if (where === 'local' && fromLauncher && disposition !== 'new-window') return 'page';
  if (mayOpen(where)) return 'window';
  return where === 'web' ? 'browser' : 'nowhere';
}

/** Where an app's page in the main window goes as it navigates: it stays on its own origin, and on a blank page; another
 *  app's page shows as a page of its own; the launcher's address shows the launcher; the web opens in the system
 *  browser; and other schemes go nowhere. */
export type Going = 'stay' | 'page' | 'launcher' | 'browser' | 'nowhere';

export function pageGoing(address: string, own: string, launcher: string): Going {
  const where = place(address, launcher);
  switch (where) {
    case 'launcher':
      return 'launcher';
    case 'local':
      return URL.parse(address)?.origin === own ? 'stay' : 'page';
    case 'blank':
      return 'stay';
    case 'web':
      return 'browser';
    case 'other':
      return 'nowhere';
  }
}

/** The origin of an app's page the launcher names, if it is one: plain http on loopback with a port, as an origin. */
export function pageOrigin(value: unknown, launcher: string): string | null {
  if (typeof value !== 'string' || place(value, launcher) !== 'local') return null;
  return URL.parse(value)?.origin === value ? value : null;
}

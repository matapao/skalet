// The apps' pages open in the desktop app's window, as the launcher's bar shows them (desktop.ts): what the shell says
// is open, taken only as it should be, and the name each page goes by. No DOM, so its tests run on plain Node.
import type { AppView } from './apps.ts';

export type OpenPage = { origin: string; title: string };
export type PageList = { open: OpenPage[]; shown: string | null };

export const NONE: PageList = { open: [], shown: null };

/** The pages as the shell tells them, taken only as they should be: else none. */
export function readPages(value: unknown): PageList {
  if (typeof value !== 'object' || value === null) return NONE;
  const open: unknown = Reflect.get(value, 'open');
  const shown: unknown = Reflect.get(value, 'shown');
  if (!Array.isArray(open)) return NONE;
  const pages = open.filter(
    (page: unknown): page is OpenPage =>
      typeof page === 'object' &&
      page !== null &&
      'origin' in page &&
      typeof page.origin === 'string' &&
      'title' in page &&
      typeof page.title === 'string',
  );
  const list = pages.map(({ origin, title }) => ({ origin, title }));
  return { open: list, shown: typeof shown === 'string' && list.some((page) => page.origin === shown) ? shown : null };
}

/** The app whose listener a page's origin is, if one is. */
export function appOf(origin: string, apps: readonly AppView[]): AppView | undefined {
  return apps.find((app) =>
    app.listeners.some((listener) => listener.url !== null && URL.parse(listener.url)?.origin === origin),
  );
}

/** The name a page goes by in the bar: its app's; else its title; else its origin. */
export function pageName(page: OpenPage, app: AppView | undefined): string {
  return app?.name ?? (page.title || page.origin);
}

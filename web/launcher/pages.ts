// The apps' pages open in the workspace's window, as the launcher's bar shows them (workspace-pages.ts): what the controller reports
// is open, taken only as it should be, the name each page goes by, and which one is in front.
import type { AppView } from './apps.ts';

export type OpenPage = { origin: string; title: string };
export type PageList = { open: OpenPage[]; shown: string | null };

export const NONE: PageList = { open: [], shown: null };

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

/** Tells the document what came to the front, whichever way it came: an app's tile, the bar or the dock, a pane, the
 *  sidebar, or the workspace as it was left. 'skalet:opened' names the app by its id, or '' for the App menu. */
export function frontChanges(apps: () => readonly AppView[]): (pages: PageList) => void {
  let front = '';
  return ({ shown }) => {
    const app = (shown === null ? undefined : appOf(shown, apps()))?.id ?? '';
    if (app === front) return;
    front = app;
    document.dispatchEvent(new CustomEvent('skalet:opened', { detail: app }));
  };
}

// The apps' pages in the main window. An app's page the launcher opens (routes.ts) shows there, below the launcher's bar
// and left of its sidebar (layout.ts), in a view of its own on the app's own loopback origin: the origin that keeps
// the app's storage, as a browser's tab does. Its view is hardened as every window is (main.ts). One page shows at a
// time, or none, and then the launcher does. There is one page per origin: opening an app again shows its page as it
// was left, and only an address deeper than the origin's root takes the page there. Through the preload (preload.cts),
// the launcher's page says which page shows, closes one, and says the room its bar and sidebar take; the shell tells
// it the pages open on every change, and again whenever it loads.
import {
  dialog,
  WebContentsView,
  type BrowserWindow,
  type IpcMainEvent,
  type WebContents,
  type WebPreferences,
} from 'electron';
import { frame, readInset, type Inset } from './layout.js';
import { sshDestination } from './remote.js';
import { pageOrigin, place } from './routes.js';

/** What the launcher is told: the pages open, by origin, with their titles, and the one shown (null: the launcher). */
type PageList = { open: { origin: string; title: string }[]; shown: string | null };

export type Pages = {
  /** Shows the page on url's origin: opened at url when there is none, taken to url when url is deeper than its root. */
  open(url: string): void;
  /** Shows the page on this origin, or the launcher: for null, or for an origin with no page. */
  show(origin: string | null): void;
  /** The origin of the page these web contents are, if they are one of these pages. */
  originOf(contents: WebContents): string | undefined;
  /** Whether the launcher's page, as it is now loaded, has said the room its bar takes. A launcher that hasn't (an
   *  older Skalet's, with no bar of pages) has no way back from a page, so the apps it opens get windows of their own. */
  ready(): boolean;
};

export type PageOptions = {
  launcher: string;
  webPreferences: WebPreferences;
  backgroundColor: string;
  /** Opens another Skalet, by its SSH destination, in a window of its own. */
  connect: (destination: string) => void;
};

type Page = { view: WebContentsView; origin: string };

export function appPages(
  window: BrowserWindow,
  { launcher, webPreferences, backgroundColor, connect }: PageOptions,
): Pages {
  const pages = new Map<string, Page>();
  const origins = new WeakMap<WebContents, string>();
  let shown: string | null = null;
  let room: Inset = { top: 0, right: 0 };
  let spoken = false;

  const list = (): PageList => ({
    open: [...pages.values()].map(({ view, origin }) => ({ origin, title: view.webContents.getTitle() })),
    shown,
  });
  const tell = () => {
    if (!window.isDestroyed()) window.webContents.send('desktop:pages', list());
  };

  function layout() {
    if (window.isDestroyed()) return;
    const [width = 0, height = 0] = window.getContentSize();
    const bounds = frame({ width, height }, room, window.webContents.getZoomFactor());
    for (const { view, origin } of pages.values()) {
      if (origin === shown) view.setBounds(bounds);
      view.setVisible(origin === shown);
    }
  }

  function show(origin: string | null) {
    shown = origin !== null && pages.has(origin) ? origin : null;
    layout();
    if (!window.isDestroyed()) (shown === null ? window.webContents : pages.get(shown)?.view.webContents)?.focus();
    tell();
  }

  /** A page is taken out of the window once its web contents are gone: closed from the bar, or with the window. */
  function forget(origin: string, view: WebContentsView) {
    if (pages.get(origin)?.view !== view) return;
    pages.delete(origin);
    if (!window.isDestroyed()) window.contentView.removeChildView(view);
    if (shown === origin) show(null);
    else tell();
  }

  function add(origin: string, url: string) {
    const view = new WebContentsView({ webPreferences });
    view.setBackgroundColor(backgroundColor);
    const contents = view.webContents;
    origins.set(contents, origin);
    pages.set(origin, { view, origin });
    window.contentView.addChildView(view);
    contents.on('page-title-updated', tell);
    contents.once('destroyed', () => forget(origin, view));
    // A page that asks before it is left (beforeunload) is left as a browser's tab is: when the person says so.
    contents.on('will-prevent-unload', (event) => {
      const answer = dialog.showMessageBoxSync(window, {
        type: 'question',
        buttons: ['Leave', 'Stay'],
        defaultId: 0,
        cancelId: 1,
        message: 'Leave this page?',
        detail: 'Changes on it may not be saved.',
      });
      if (answer === 0) event.preventDefault();
    });
    // A page that doesn't load shows what its load got, as a tab does.
    void contents.loadURL(url).catch(() => undefined);
  }

  function open(url: string) {
    const origin = URL.parse(url)?.origin;
    if (!origin || place(url, launcher) !== 'local') return;
    const page = pages.get(origin);
    if (!page) add(origin, url);
    else if (url !== origin + '/') void page.view.webContents.loadURL(url).catch(() => undefined);
    show(origin);
  }

  /** Whether a message comes from the launcher's page in this window: its main frame, on the launcher's origin. */
  const fromLauncher = ({ senderFrame }: IpcMainEvent) =>
    senderFrame !== null && senderFrame.parent === null && place(senderFrame.url, launcher) === 'launcher';
  const ipc = window.webContents.ipc;
  ipc.on('desktop:show', (event, origin: unknown) => {
    if (fromLauncher(event)) show(pageOrigin(origin, launcher));
  });
  ipc.on('desktop:close', (event, origin: unknown) => {
    const page = fromLauncher(event) ? pages.get(pageOrigin(origin, launcher) ?? '') : undefined;
    page?.view.webContents.close({ waitForBeforeUnload: true });
  });
  ipc.on('desktop:connect', (event, destination: unknown) => {
    const checked = fromLauncher(event) ? sshDestination(destination) : undefined;
    if (checked) connect(checked);
  });
  ipc.on('desktop:inset', (event, top: unknown, right: unknown) => {
    const inset = fromLauncher(event) ? readInset(top, right) : undefined;
    if (!inset) return;
    room = inset;
    spoken = true;
    layout();
  });
  window.webContents.on('did-finish-load', tell);
  // A new page in the main window says it again: one refused (will-navigate) leaves the page loaded as it was.
  window.webContents.on('did-navigate', () => {
    spoken = false;
  });
  window.on('resize', layout);
  // The pages go with the window, as a browser's tabs go with its window.
  window.once('closed', () => {
    for (const { view } of pages.values()) view.webContents.close();
  });

  return {
    open,
    show,
    originOf: (contents) => origins.get(contents),
    ready: () => spoken && !window.isDestroyed(),
  };
}

// The apps' pages in the main window. An app's page the launcher opens (routes.ts) shows there, below the launcher's bar
// and left of its sidebar (layout.ts), in a view of its own on the app's own loopback origin: the origin that keeps
// the app's storage, as a browser's tab does. Its view is hardened as every window is (main.ts). The room is tiled as
// a terminal's is (tiles.ts): split right or down in any arrangement, each pane showing one page, or none yet, with a
// thin line between panes that the launcher draws in the gap beneath them and that a drag moves. Or the launcher shows,
// and no page. There is one page per origin: opening an app again shows its page as it was left, in the focused pane
// unless a pane shows it already, and only an address deeper than the origin's root takes the page there. Through the
// preload (preload.cts), the launcher's page says which page shows, closes one, says the room its bar and sidebar
// take, and asks for splits, moves, resizes and a tab's menu; the shell tells it the pages open and where the panes
// are on every change, and again whenever it loads. The panes are kept in the shell's profile for the next start
// (tiles-file.ts); a page kept there that no longer loads drops out.
import path from 'node:path';
import {
  app,
  dialog,
  Menu,
  WebContentsView,
  type BrowserWindow,
  type IpcMainEvent,
  type MenuItemConstructorOptions,
  type WebContents,
  type WebPreferences,
} from 'electron';
import { frame, readInset, type Inset } from './layout.js';
import { sshDestination } from './remote.js';
import { pageOrigin, place as placeOf } from './routes.js';
import { loadTiles, saveTiles, TILES_FILE } from './tiles-file.js';
import {
  arrange,
  closePane,
  dropPage,
  even,
  focused,
  focusPane,
  neighbour,
  panes,
  paneWith,
  place,
  readAction,
  resize,
  showPage,
  split,
  tabMenu,
  type Rect,
  type TileAction,
  type Tiles,
} from './tiles.js';

/** How long the panes rest before they are written to the profile: a drag's many resizes are written once. */
const SAVE_MS = 300;
/** Chromium's code for a load another load took over, which is no failure of the page's. */
const ABORTED = -3;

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
  /** What the View menu asks of the panes: a split, a pane closed, the focus moved. */
  tiles(action: TileAction): void;
  /** Shows or hides the launcher's sidebar, as its own button does. */
  sidebar(): void;
};

export type PageOptions = {
  launcher: string;
  webPreferences: WebPreferences;
  backgroundColor: string;
  /** Opens another Skalet, by its SSH destination, in a window of its own. */
  connect: (destination: string) => void;
};

type Page = { view: WebContentsView; origin: string };

/** A rectangle of the window's pixels in the launcher's CSS pixels, at its zoom. */
const css = (rect: Rect, zoom: number): Rect => ({
  x: rect.x / zoom,
  y: rect.y / zoom,
  width: rect.width / zoom,
  height: rect.height / zoom,
});

export function appPages(
  window: BrowserWindow,
  { launcher, webPreferences, backgroundColor, connect }: PageOptions,
): Pages {
  const pages = new Map<string, Page>();
  const origins = new WeakMap<WebContents, string>();
  const asOrigin = (value: unknown) => pageOrigin(value, launcher) ?? undefined;
  const asUrl = (value: unknown) =>
    typeof value === 'string' && placeOf(value, launcher) === 'local' ? value : undefined;
  const file = path.join(app.getPath('userData'), TILES_FILE);
  let { tiles, visible } = loadTiles(file, asOrigin);
  /** Whether the views step aside while a tab is dragged, so the launcher beneath shows where it would go. */
  let lifted = false;
  let room: Inset = { top: 0, right: 0 };
  let spoken = false;
  let saving: ReturnType<typeof setTimeout> | undefined;
  /** Pages opened again from the profile, until they load: one that doesn't drops out. */
  const restoring = new Set<string>();

  const zoom = () => {
    const factor = window.webContents.getZoomFactor();
    return Number.isFinite(factor) && factor > 0 ? factor : 1;
  };
  const roomRect = (): Rect => {
    const [width = 0, height = 0] = window.getContentSize();
    return frame({ width, height }, room, zoom());
  };
  /** The page the launcher's bar marks as shown: the focused pane's, else another pane's; none while it shows. */
  const shown = (): string | null => {
    if (!visible || lifted) return null;
    return focused(tiles)?.origin ?? panes(tiles.root).find((pane) => pane.origin !== null)?.origin ?? null;
  };

  const list = () => {
    const scale = zoom();
    const placed = arrange(tiles.root, roomRect());
    return {
      open: [...pages.values()].map(({ view, origin }) => ({ origin, title: view.webContents.getTitle() })),
      shown: shown(),
      tiles: {
        visible: (visible || lifted) && spoken,
        lifted,
        focus: tiles.focus,
        room: css(roomRect(), scale),
        panes: placed.panes.map(({ id, origin, rect }) => ({ id, origin, rect: css(rect, scale) })),
        separators: placed.separators.map(({ id, dir, gap, box }) => ({
          id,
          dir,
          gap: css(gap, scale),
          box: css(box, scale),
        })),
      },
    };
  };
  const tell = () => {
    if (!window.isDestroyed()) window.webContents.send('desktop:pages', list());
  };
  const writeNow = () => {
    clearTimeout(saving);
    saving = undefined;
    try {
      saveTiles(file, { tiles, visible });
    } catch (error) {
      console.error(`Skalet: the panes weren't kept: ${(error as Error).message}`);
    }
  };
  const save = () => {
    clearTimeout(saving);
    saving = setTimeout(writeNow, SAVE_MS);
  };

  function layout() {
    if (window.isDestroyed()) return;
    const placed = arrange(tiles.root, roomRect());
    const at = new Map<string, Rect>();
    if (visible && !lifted && spoken)
      for (const pane of placed.panes) if (pane.origin !== null) at.set(pane.origin, pane.rect);
    for (const { view, origin } of pages.values()) {
      const rect = at.get(origin);
      if (rect) view.setBounds(rect);
      view.setVisible(rect !== undefined);
    }
  }

  /** The panes changed: laid out, told, and kept. Shown unless there are none. */
  function change(next: Tiles, show = visible) {
    tiles = next;
    visible = show && tiles.root !== null;
    layout();
    tell();
    save();
  }

  /** The keyboard goes to the focused pane's page, or to the launcher when it shows or the pane shows none. */
  function focusShown() {
    if (window.isDestroyed()) return;
    const origin = visible ? focused(tiles)?.origin : undefined;
    const page = origin ? pages.get(origin) : undefined;
    (page ? page.view.webContents : window.webContents).focus();
  }

  function show(origin: string | null) {
    if (origin === null || !pages.has(origin)) change(tiles, false);
    else change(showPage(tiles, origin), true);
    focusShown();
  }

  /** A page is taken out of the window once its web contents are gone: closed from the bar, or with the window. */
  function forget(origin: string, view: WebContentsView) {
    if (pages.get(origin)?.view !== view) return;
    pages.delete(origin);
    restoring.delete(origin);
    if (!window.isDestroyed()) window.contentView.removeChildView(view);
    change(dropPage(tiles, origin));
  }

  function add(origin: string, url: string) {
    const view = new WebContentsView({ webPreferences });
    view.setBackgroundColor(backgroundColor);
    view.setVisible(false);
    const contents = view.webContents;
    origins.set(contents, origin);
    pages.set(origin, { view, origin });
    window.contentView.addChildView(view);
    contents.on('page-title-updated', tell);
    contents.once('destroyed', () => forget(origin, view));
    // A click in a pane's page gives that pane the focus.
    contents.on('focus', () => {
      const pane = paneWith(tiles, origin);
      if (!pane || tiles.focus === pane.id) return;
      tiles = { ...tiles, focus: pane.id };
      tell();
      save();
    });
    contents.on('did-finish-load', () => restoring.delete(origin));
    contents.on('did-fail-load', (_event, code, _description, _url, mainFrame) => {
      if (mainFrame && code !== ABORTED && restoring.has(origin)) contents.close();
    });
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

  /** The page on url's origin, opened when there is none: its origin, or undefined for no app's page. */
  function pageAt(url: string): string | undefined {
    const origin = URL.parse(url)?.origin;
    if (!origin || placeOf(url, launcher) !== 'local') return undefined;
    const page = pages.get(origin);
    if (!page) add(origin, url);
    else if (url !== origin + '/') void page.view.webContents.loadURL(url).catch(() => undefined);
    return origin;
  }

  function open(url: string) {
    const origin = pageAt(url);
    if (origin) show(origin);
  }

  /** A tab's menu, as the system draws menus: over the panes, which the launcher's own can't be. */
  function tabMenuAt(origin: string, x: number, y: number) {
    if (window.isDestroyed() || !pages.has(origin)) return;
    const scale = zoom();
    const items = tabMenu(tiles, origin).map(({ label, action, enabled }) => ({
      label,
      enabled,
      click: () => act(action),
    }));
    Menu.buildFromTemplate(items).popup({ window, x: Math.round(x * scale), y: Math.round(y * scale) });
  }

  function act(action: TileAction) {
    if (action.do !== 'lift') lifted = false;
    switch (action.do) {
      case 'split':
        if (action.origin !== null && !pages.has(action.origin)) return;
        change(split(tiles, action.side, action.origin, action.pane), true);
        focusShown();
        return;
      case 'place': {
        const origin = pageAt(action.url);
        if (!origin) return;
        change(place(tiles, action.pane, origin), true);
        focusShown();
        return;
      }
      case 'close':
        change(closePane(tiles, action.pane));
        focusShown();
        return;
      case 'focus':
        change(focusPane(tiles, action.pane), true);
        focusShown();
        return;
      case 'move': {
        const next = neighbour(arrange(tiles.root, roomRect()), tiles.focus, action.side);
        if (next === undefined) return;
        change(focusPane(tiles, next), true);
        focusShown();
        return;
      }
      case 'resize':
        change(resize(tiles, action.split, action.ratio));
        return;
      case 'even':
        change(even(tiles, action.split));
        return;
      case 'lift':
        lifted = action.on;
        layout();
        tell();
        return;
      case 'menu':
        tabMenuAt(action.origin, action.x, action.y);
        return;
    }
  }

  /** Whether a message comes from the launcher's page in this window: its main frame, on the launcher's origin. */
  const fromLauncher = ({ senderFrame }: IpcMainEvent) =>
    senderFrame !== null && senderFrame.parent === null && placeOf(senderFrame.url, launcher) === 'launcher';
  const ipc = window.webContents.ipc;
  ipc.on('desktop:show', (event, origin: unknown) => {
    if (fromLauncher(event)) show(pageOrigin(origin, launcher));
  });
  ipc.on('desktop:close', (event, origin: unknown) => {
    const page = fromLauncher(event) ? pages.get(pageOrigin(origin, launcher) ?? '') : undefined;
    page?.view.webContents.close({ waitForBeforeUnload: true });
  });
  ipc.on('desktop:tiles', (event, value: unknown) => {
    const action = fromLauncher(event) ? readAction(value, asOrigin, asUrl) : undefined;
    if (action) act(action);
  });
  ipc.on('desktop:connect', (event, destination: unknown) => {
    const checked = fromLauncher(event) ? sshDestination(destination) : undefined;
    if (checked) connect(checked);
  });
  ipc.on('desktop:inset', (event, top: unknown, right: unknown) => {
    const inset = fromLauncher(event) ? readInset(top, right) : undefined;
    if (!inset) return;
    // The launcher says its room again each time it draws its bar: only a change is laid out and told back.
    if (spoken && inset.top === room.top && inset.right === room.right) return;
    room = inset;
    spoken = true;
    layout();
    tell();
  });
  window.webContents.on('did-finish-load', tell);
  // A new page in the main window says it again: one refused (will-navigate) leaves the page loaded as it was.
  window.webContents.on('did-navigate', () => {
    spoken = false;
    layout();
  });
  window.on('resize', () => {
    layout();
    tell();
  });
  // The pages go with the window, as a browser's tabs go with its window; the panes are kept as they were.
  window.once('closed', () => {
    if (saving !== undefined) writeNow();
    for (const { view } of pages.values()) view.webContents.close();
  });
  // The pages the panes showed at the last quit open again; one that no longer loads drops out.
  for (const pane of panes(tiles.root))
    if (pane.origin !== null) {
      restoring.add(pane.origin);
      add(pane.origin, pane.origin + '/');
    }

  return {
    open,
    show,
    originOf: (contents) => origins.get(contents),
    ready: () => spoken && !window.isDestroyed(),
    tiles: act,
    sidebar: () => {
      if (window.isDestroyed()) return;
      void window.webContents
        .executeJavaScript("document.getElementById('sidebar-button')?.click()")
        .catch(() => undefined);
    },
  };
}

/** The View menu: the panes split, closed and walked between, the sidebar shown or hidden, and the usual items. */
export function viewMenu(pages: () => Pages | undefined): MenuItemConstructorOptions {
  const act = (action: TileAction) => () => pages()?.tiles(action);
  const move = (side: 'left' | 'right' | 'up' | 'down', label: string, key: string): MenuItemConstructorOptions => ({
    id: 'focus-' + side,
    label,
    accelerator: 'CmdOrCtrl+Alt+' + key,
    click: act({ do: 'move', side }),
  });
  return {
    label: 'View',
    submenu: [
      {
        id: 'split-right',
        label: 'Split Right',
        accelerator: 'CmdOrCtrl+D',
        click: act({ do: 'split', side: 'right', origin: null }),
      },
      {
        id: 'split-down',
        label: 'Split Down',
        accelerator: 'CmdOrCtrl+Shift+D',
        click: act({ do: 'split', side: 'down', origin: null }),
      },
      { id: 'close-pane', label: 'Close Pane', accelerator: 'CmdOrCtrl+Shift+W', click: act({ do: 'close' }) },
      { type: 'separator' },
      move('left', 'Focus the Pane on the Left', 'Left'),
      move('right', 'Focus the Pane on the Right', 'Right'),
      move('up', 'Focus the Pane Above', 'Up'),
      move('down', 'Focus the Pane Below', 'Down'),
      { type: 'separator' },
      {
        id: 'sidebar',
        label: 'Show or Hide the Sidebar',
        accelerator: 'CmdOrCtrl+Shift+S',
        click: () => pages()?.sidebar(),
      },
      { type: 'separator' },
      { role: 'reload' },
      { role: 'forceReload' },
      { role: 'toggleDevTools' },
      { type: 'separator' },
      { role: 'resetZoom' },
      { role: 'zoomIn' },
      { role: 'zoomOut' },
      { type: 'separator' },
      { role: 'togglefullscreen' },
    ],
  };
}

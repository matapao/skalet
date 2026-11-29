// Skalet's desktop shell. It starts Skalet's core, the skalet binary inside the packed app or the checkout's bin/skalet,
// and shows its launcher in the main window, or opens the Skalet that already owns the data folder and leaves that one
// running (core.ts). The main window stays on the launcher's origin, and the apps the launcher opens show in it too,
// each in a page of its own on its own loopback origin, below the launcher's bar (pages.ts). window.open also opens
// child windows: on the launcher, on blank pages, and on apps' own loopback origins when a page of an app opens one, a
// window of its own is asked for (shift-click), or the launcher has no bar of pages (an older Skalet's); any other web
// address opens in the system browser, and other schemes are refused (routes.ts). Every window and page is sandboxed, with context isolation, no Node integration, no
// <webview> and no Web Bluetooth, and pages get no permission but fullscreen, and no device; the launcher's page in the
// main window alone has a preload, its way to its pages (preload.cts). Quitting stops the Skalet this shell started,
// after asking while its apps report work in progress; a signal quits without asking.
import { existsSync } from 'node:fs';
import path from 'node:path';
import {
  app,
  BrowserWindow,
  dialog,
  nativeTheme,
  session,
  shell,
  type BrowserWindowConstructorOptions,
  type WebContents,
} from 'electron';
import { mayQuit, startCore, type Core } from './core.js';
import { appPages, type Pages } from './pages.js';
import { mayNavigate, opening, pageGoing, place } from './routes.js';

// Chromium's profile goes apart from Skalet's account folder, which has the app's name in the same place.
app.setPath('userData', process.env.SKALET_DESKTOP_DATA || path.join(app.getPath('appData'), 'Skalet Desktop'));
app.enableSandbox();

/** The skalet binary: inside the packed app, or the checkout's bin/ when the shell runs from desktop/. */
const BINARY = path.join(
  app.isPackaged ? path.join(process.resourcesPath, 'skalet') : path.join(import.meta.dirname, '..', '..', '..', 'bin'),
  'skalet' + (process.platform === 'win32' ? '.exe' : ''),
);
/** The launcher's way to its pages, which only its page in the main window has. */
const PRELOAD = path.join(import.meta.dirname, 'preload.cjs');
const PERMITTED = new Set(['fullscreen']);
/** The launcher's background (web/shared/base.css), so its window opens without a flash. */
const PAPER = { light: '#f7f8f6', dark: '#151918' };

const windowOptions: BrowserWindowConstructorOptions = {
  width: 1280,
  height: 860,
  autoHideMenuBar: true,
  webPreferences: {
    sandbox: true,
    contextIsolation: true,
    nodeIntegration: false,
    webviewTag: false,
    disableBlinkFeatures: 'WebBluetooth',
  },
};

let starting: Promise<Core> | undefined;
let origin = '';
let main: BrowserWindow | undefined;
let pages: Pages | undefined;
let quitting = false;
let stopped = false;
/** Quit was asked and waits for the person's answer; a signal quits without asking, and answers a question asked. */
let confirming = false;
let signalled = false;
let asking: AbortController | undefined;
const launcherPages = new WeakSet<WebContents>();

function fail(message: string) {
  console.error(`Skalet: ${message}`);
  if (!quitting) dialog.showErrorBox('Skalet', message);
  app.quit();
}

function openInBrowser(url: string) {
  shell.openExternal(url).catch((error: Error) => console.error(`Skalet: could not open ${url}: ${error.message}`));
}

function showLauncher() {
  if (!origin || quitting) return;
  if (main && !main.isDestroyed()) {
    if (main.isMinimized()) main.restore();
    main.focus();
    return;
  }
  const backgroundColor = nativeTheme.shouldUseDarkColors ? PAPER.dark : PAPER.light;
  const { webPreferences } = windowOptions;
  main = new BrowserWindow({
    ...windowOptions,
    title: 'Skalet',
    backgroundColor,
    webPreferences: { ...webPreferences, preload: PRELOAD },
  });
  launcherPages.add(main.webContents);
  pages = appPages(main, { launcher: origin, webPreferences: webPreferences ?? {}, backgroundColor });
  main.loadURL(origin + '/').catch((error: Error & { code?: string }) => {
    if (error.code !== 'ERR_ABORTED') fail(`The launcher at ${origin} did not load: ${error.message}`);
  });
}

/** Shows an app's page in the main window, which opens again first if it was closed. */
function showPage(url: string) {
  showLauncher();
  pages?.open(url);
}

/** Where an app's page in the main window may go as it navigates (pageGoing): else nowhere, or there another way. */
function navigatePage(event: { preventDefault(): void }, url: string, own: string) {
  const going = pageGoing(url, own, origin);
  if (going === 'stay') return;
  event.preventDefault();
  if (going === 'page') showPage(url);
  else if (going === 'launcher') pages?.show(null);
  else if (going === 'browser') openInBrowser(url);
}

/** Every page's way out: window.open, navigation and redirects, checked against the launcher's origin. */
function guard(contents: WebContents) {
  contents.setWindowOpenHandler(({ url, disposition }) => {
    const fromLauncher = place(contents.getURL(), origin) === 'launcher' && pages?.ready() === true;
    switch (opening(place(url, origin), fromLauncher, disposition)) {
      case 'page':
        showPage(url);
        return { action: 'deny' };
      case 'window':
        return { action: 'allow', overrideBrowserWindowOptions: windowOptions };
      case 'browser':
        openInBrowser(url);
        return { action: 'deny' };
      case 'nowhere':
        return { action: 'deny' };
    }
  });
  const navigate = (event: { preventDefault(): void }, url: string) => {
    const own = pages?.originOf(contents);
    if (own !== undefined) {
      navigatePage(event, url, own);
      return;
    }
    const where = place(url, origin);
    if (mayNavigate(where, launcherPages.has(contents))) return;
    event.preventDefault();
    if (where === 'web') openInBrowser(url);
  };
  contents.on('will-navigate', (event) => navigate(event, event.url));
  contents.on('will-redirect', (event) => {
    if (event.isMainFrame) navigate(event, event.url);
  });
  contents.on('will-attach-webview', (event) => event.preventDefault());
}

/** Asks before quitting while apps report work in progress: quitting stops them mid-way. */
async function confirmQuit() {
  if (signalled) return true;
  asking = new AbortController();
  const options = {
    type: 'question' as const,
    buttons: ['Quit', 'Cancel'],
    defaultId: 1,
    cancelId: 1,
    message: 'Apps are working. Quit anyway?',
    signal: asking.signal,
  };
  try {
    const window = main && !main.isDestroyed() ? main : undefined;
    const answer = window ? await dialog.showMessageBox(window, options) : await dialog.showMessageBox(options);
    return answer.response === 0 || signalled;
  } finally {
    asking = undefined;
  }
}

/** A signal quits without asking. Electron installs its own SIGINT and SIGTERM handlers as it gets ready, which quit
 *  as a person does and replace any set before; so these go in once it is ready, and replace Electron's. */
function quitOnSignals() {
  for (const signal of ['SIGINT', 'SIGTERM'] as const)
    process.on(signal, () => {
      signalled = true;
      asking?.abort();
      app.quit();
    });
}

async function start() {
  quitOnSignals();
  session.defaultSession.setPermissionRequestHandler((_contents, permission, answer) =>
    answer(PERMITTED.has(permission)),
  );
  session.defaultSession.setPermissionCheckHandler((_contents, permission) => PERMITTED.has(permission));
  session.defaultSession.setDevicePermissionHandler(() => false);
  if (!app.isPackaged && !existsSync(BINARY)) {
    fail(`There is no ${BINARY}. Build it in the repository: go build -o bin/skalet ./cmd/skalet`);
    return;
  }
  starting = startCore({
    binary: BINARY,
    node: process.execPath,
    onExit: (code, signal) => {
      if (!quitting) fail(`Skalet stopped (${signal ?? `exit code ${code}`}).`);
    },
  });
  try {
    origin = (await starting).launcher;
  } catch (error) {
    fail(`Skalet did not start: ${(error as Error).message}`);
    return;
  }
  showLauncher();
}

if (!app.requestSingleInstanceLock()) app.quit();
else {
  app.on('web-contents-created', (_event, contents) => guard(contents));
  app.on('second-instance', showLauncher);
  app.on('activate', showLauncher);
  app.on('window-all-closed', () => {
    if (process.platform !== 'darwin') app.quit();
  });
  // Quit stops the Skalet this shell started (gracefully, then killed after a grace period) before the shell exits;
  // while its apps report work in progress, the person is asked first.
  app.on('before-quit', (event) => {
    const started = starting;
    if (!started || stopped) return;
    event.preventDefault();
    if (quitting || confirming) return;
    confirming = true;
    void started
      .then(
        (core) => mayQuit(core, signalled, confirmQuit),
        () => true,
      )
      .catch(() => true)
      .then((quit) => {
        confirming = false;
        if (!quit) {
          showLauncher();
          return;
        }
        quitting = true;
        for (const window of BrowserWindow.getAllWindows()) window.hide();
        void started
          .then(
            (core) => core.stop(),
            () => undefined,
          )
          .finally(() => {
            stopped = true;
            app.quit();
          });
      });
  });
  void app.whenReady().then(start, (error: Error) => fail(error.message));
}

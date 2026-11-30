// Skalet's desktop shell. It attaches to Skalet's service, the Skalet that runs as its own OS user, when one answers,
// sending it the owner's token once it proves it holds its hash, and leaves it running (service.ts); else, once the person chose to run Skalet as
// themselves (asked once, user.ts), it starts Skalet's core as `serve --as-me`, the skalet binary inside the packed app
// or the checkout's bin/skalet, and shows its launcher in the main window, or opens the Skalet that already owns the
// data folder and leaves that one running (core.ts). The main window stays on the launcher's origin, and the apps the launcher opens show in it too,
// each in a page of its own on its own loopback origin, below the launcher's bar (pages.ts). window.open also opens
// child windows: on the launcher, on blank pages, and on apps' own loopback origins when a page of an app opens one, a
// window of its own is asked for (shift-click), or the launcher has no bar of pages (an older Skalet's); any other web
// address opens in the system browser, and other schemes are refused (routes.ts). Every window and page is sandboxed, with context isolation, no Node integration, no
// <webview> and no Web Bluetooth, and pages get no permission but fullscreen, and no device; the launcher's page in the
// main window alone has a preload, its way to its pages (preload.cts). Quitting stops the Skalet this shell started,
// after asking while its apps report work in progress; a signal quits without asking. Run as --connect=<user@host>, an
// instance shows the Skalet on another computer instead, reached over the person's own SSH, in a profile of its own
// (remote.ts); quitting it ends the connection and leaves that Skalet running.
import { spawn } from 'node:child_process';
import { existsSync } from 'node:fs';
import { userInfo } from 'node:os';
import path from 'node:path';
import {
  app,
  BrowserWindow,
  dialog,
  Menu,
  nativeTheme,
  session,
  shell,
  type BrowserWindowConstructorOptions,
  type MenuItemConstructorOptions,
  type WebContents,
} from 'electron';
import { mayQuit, startCore, type Core } from './core.js';
import { appPages, type Pages } from './pages.js';
import { connectCore, sshDestination } from './remote.js';
import { mayNavigate, opening, pageGoing, place } from './routes.js';
import {
  accountFolder,
  announcePath,
  attach,
  OwnerOrigins,
  readAnnounced,
  readChoice,
  readOwnerToken,
  writeChoice,
  type Fetch,
} from './service.js';
import { chooseUser, sendOwnerToken, tellOwnUser } from './user.js';

/** The Skalet on another computer this instance shows, by its SSH destination (--connect=user@host); else its own. */
const CONNECT = '--connect=';
const connectArg = process.argv.find((arg) => arg.startsWith(CONNECT))?.slice(CONNECT.length);
const connecting = connectArg === undefined ? undefined : sshDestination(connectArg);

// Chromium's profile goes apart from Skalet's account folder, which has the app's name in the same place. A Skalet on
// another computer has a profile of its own, so its apps' storage never meets this computer's apps' on the same ports,
// and an instance of its own, for its own single-instance claim.
const profile = process.env.SKALET_DESKTOP_DATA || path.join(app.getPath('appData'), 'Skalet Desktop');
app.setPath(
  'userData',
  connecting ? path.join(profile, 'Connected', connecting.replaceAll(/[^A-Za-z0-9.@_-]/g, '_')) : profile,
);
app.enableSandbox();

/** The skalet binary: inside the packed app, or the checkout's bin/ when the shell runs from desktop/. */
const BINARY = path.join(
  app.isPackaged ? path.join(process.resourcesPath, 'skalet') : path.join(import.meta.dirname, '..', '..', '..', 'bin'),
  'skalet' + (process.platform === 'win32' ? '.exe' : ''),
);
/** Where Skalet's service announces its launcher (service.ts). SKALET_DESKTOP_TEST_ANNOUNCE names another file for the
 *  shell's own tests, from a checkout only: a packed app takes the system's file, whatever the environment says. */
const TEST_ANNOUNCE = process.env.SKALET_DESKTOP_TEST_ANNOUNCE;
if (TEST_ANNOUNCE && app.isPackaged)
  console.error('Skalet: SKALET_DESKTOP_TEST_ANNOUNCE is for tests, and refused here');
const ANNOUNCED = TEST_ANNOUNCE && !app.isPackaged ? TEST_ANNOUNCE : announcePath(process.platform, process.env);
/** The person's choice of who Skalet runs as where no service does, in the shell's own profile. */
const CHOICE = path.join(app.getPath('userData'), 'skalet-user.json');
/** The shell's own requests to Skalet go in a session of their own: no page's, and outside the hook that adds the
 *  owner's token to the pages' requests (sendOwnerToken), with the same proxy as theirs for a Skalet on another
 *  computer. */
const OWN_PARTITION = 'skalet-shell';
const ownFetch: Fetch = (url, init) => session.fromPartition(OWN_PARTITION).fetch(url, init);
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
    title: connecting ? 'Skalet · ' + connecting : 'Skalet',
    backgroundColor,
    webPreferences: { ...webPreferences, preload: PRELOAD },
  });
  launcherPages.add(main.webContents);
  // A window on another computer's Skalet says whose it is, whatever its page's title.
  if (connecting) main.on('page-title-updated', (event) => event.preventDefault());
  pages = appPages(main, {
    launcher: origin,
    webPreferences: webPreferences ?? {},
    backgroundColor,
    connect: openConnection,
  });
  main.loadURL(origin + '/').catch((error: Error & { code?: string }) => {
    if (error.code !== 'ERR_ABORTED') fail(`The launcher at ${origin} did not load: ${error.message}`);
  });
}

/** Opens another Skalet, by its SSH destination, in an instance of this shell of its own (--connect). */
function openConnection(destination: string) {
  const args = [...(app.isPackaged ? [] : [app.getAppPath()]), CONNECT + destination];
  spawn(process.execPath, args, { detached: true, stdio: 'ignore' }).unref();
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
  if (connectArg !== undefined && !connecting) {
    fail(`${connectArg} isn't an SSH destination this app connects to: user@host, or host.`);
    return;
  }
  if (!connecting && !app.isPackaged && !existsSync(BINARY)) {
    fail(`There is no ${BINARY}. Build it in the repository: go build -o bin/skalet ./cmd/skalet`);
    return;
  }
  installMenu();
  starting = connecting
    ? connectCore({
        destination: connecting,
        onExit: () => {
          if (!quitting) fail(`The connection to ${connecting} ended.`);
        },
      })
    : localCore();
  try {
    const core = await starting;
    origin = core.launcher;
    // Every request, to loopback too, goes through the connection: the other computer's 127.0.0.1 is its Skalet's.
    if (core.proxy)
      for (const each of [session.defaultSession, session.fromPartition(OWN_PARTITION)])
        await each.setProxy({ proxyRules: core.proxy, proxyBypassRules: '<-loopback>' });
    // Skalet's service there gets its owner's token, from over the same SSH, once its launcher proves its hash.
    if (core.ownerToken)
      sendOwnerToken(session.defaultSession, new OwnerOrigins(core.launcher, core.ownerToken, ownFetch));
  } catch (error) {
    if (error === QUIT) {
      stopped = true;
      app.quit();
      return;
    }
    fail(connecting ? (error as Error).message : `Skalet did not start: ${(error as Error).message}`);
    return;
  }
  showLauncher();
}

/** The person chose to quit rather than say who Skalet runs as. */
const QUIT = new Error('the person chose to quit');
/** Whether the shell is attached to Skalet's service. */
let service = false;

/** Whether Skalet's service announces its launcher here and answers. */
async function serviceAnswers(): Promise<boolean> {
  const launcher = readAnnounced(ANNOUNCED);
  return launcher !== undefined && (await attach(launcher)) !== undefined;
}

/** Skalet's service, if one answers here: the shell attaches to it, and sends it the owner's token from the person's
 *  account folder, without which the service lets the person in nowhere, once it proves it holds the token's hash. A
 *  Skalet with no hash to prove (one run as the person) gets no token; one that fails the proof isn't attached to. */
async function findService(): Promise<Core | undefined> {
  const launcher = readAnnounced(ANNOUNCED);
  if (!launcher) return undefined;
  const token = readOwnerToken(accountFolder(process.platform, process.env, app.getPath('home')));
  const core = await attach(launcher);
  if (!core) return undefined;
  if (!token)
    throw new Error(
      "Skalet runs as its own user here, but your account folder has no owner's token: run skalet system install " +
        'from your own account, as an administrator, to have one.',
    );
  const owner = new OwnerOrigins(launcher, token, ownFetch);
  if ((await owner.proof()) === 'failed')
    throw new Error(
      "The Skalet that answers here couldn't prove it holds your owner's token's hash, so the token wasn't sent: it " +
        "isn't the service skalet system install set up from your account. Run that again, from your own account.",
    );
  service = true;
  sendOwnerToken(session.defaultSession, owner);
  return core;
}

/** Skalet here: its service when one answers; else Skalet as the person, once they chose so, asked once (user.ts). */
async function localCore(): Promise<Core> {
  const found = await findService();
  if (found) return found;
  if (readChoice(CHOICE) !== 'as-me') {
    const decided = await chooseUser(BINARY, serviceAnswers);
    if (decided === 'quit') throw QUIT;
    if (decided === 'own-user') {
      const attached = await findService();
      if (attached) return attached;
      throw new Error("Skalet's service stopped answering as the shell attached to it.");
    }
    writeChoice(CHOICE, 'as-me');
    console.log(`Skalet: runs as ${userInfo().username}, not its own user: the person's choice (${CHOICE})`);
  }
  return startCore({
    binary: BINARY,
    node: process.execPath,
    asMe: true,
    onExit: (code, signal) => {
      if (!quitting) fail(`Skalet stopped (${signal ?? `exit code ${code}`}).`);
    },
  });
}

/** Shows or changes who Skalet runs as. A service set up from here is attached to as the shell starts again. */
async function changeUser() {
  if (connecting) return;
  if (service) {
    await tellOwnUser(BINARY);
    return;
  }
  const decided = await chooseUser(BINARY, serviceAnswers);
  if (decided === 'quit') {
    app.quit();
    return;
  }
  writeChoice(CHOICE, decided);
  if (decided === 'own-user') {
    app.relaunch();
    app.quit();
  }
}

/** The shell's menu: the system's usual items, and "Skalet's User…", which shows or changes who Skalet runs as. */
function installMenu() {
  const user: MenuItemConstructorOptions = { label: "Skalet's User…", click: () => void changeUser() };
  const usual: MenuItemConstructorOptions[] = [{ role: 'editMenu' }, { role: 'viewMenu' }, { role: 'windowMenu' }];
  const first: MenuItemConstructorOptions =
    process.platform === 'darwin'
      ? {
          role: 'appMenu',
          submenu: [
            { role: 'about' },
            { type: 'separator' },
            user,
            { type: 'separator' },
            { role: 'services' },
            { type: 'separator' },
            { role: 'hide' },
            { role: 'hideOthers' },
            { role: 'unhide' },
            { type: 'separator' },
            { role: 'quit' },
          ],
        }
      : { label: 'File', submenu: [user, { type: 'separator' }, { role: 'quit' }] };
  Menu.setApplicationMenu(Menu.buildFromTemplate([first, ...usual]));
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

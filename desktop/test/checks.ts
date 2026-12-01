// Checks of a running desktop shell that the test of the shell from desktop/ (app.ts) and the test of the packed app
// (packed.ts) share.
import assert from 'node:assert/strict';
import type { ElectronApplication, Page } from 'playwright-core';
import { sleep, until } from './support.js';

const windows = (app: ElectronApplication) => app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows().length);

/** The page has no Node, no Web Bluetooth and no <webview>, its renderer runs in the system's sandbox, and no preload is
 *  registered for every page. The launcher's page in the main window (launcher) has its way to its pages and to
 *  another Skalet, the panes its pages tile into and the window's setups, with its seven calls only; no other page has it. */
export async function checkHardening(app: ElectronApplication, page: Page, launcher = false) {
  const globals = await page.evaluate(() => {
    document.body.append(Object.assign(document.createElement('webview'), { src: 'https://example.com/' }));
    return [typeof require, typeof process, typeof module, typeof Buffer, typeof Reflect.get(navigator, 'bluetooth')];
  });
  assert.deepEqual(
    globals,
    ['undefined', 'undefined', 'undefined', 'undefined', 'undefined'],
    'no Node globals in the page, and no Web Bluetooth',
  );
  const bridge = await page.evaluate(() => {
    const value: unknown = Reflect.get(window, 'skaletDesktop');
    return typeof value === 'object' && value !== null ? Object.keys(value).sort() : typeof value;
  });
  assert.deepEqual(
    bridge,
    launcher ? ['close', 'connect', 'inset', 'onPages', 'setups', 'show', 'tiles'] : 'undefined',
    "the launcher's way",
  );
  await sleep(500);
  const renderer = await app.evaluate(({ app: electronApp, session, webContents }, url) => {
    const contents = webContents.getAllWebContents();
    const pid = contents.find((page) => page.getURL() === url)?.getOSProcessId();
    return {
      sandboxed: electronApp.getAppMetrics().find((process) => process.pid === pid)?.sandboxed ?? null,
      preloads: session.defaultSession.getPreloadScripts().length,
      webviews: contents.filter((page) => page.getType() === 'webview').length,
    };
  }, page.url());
  assert.deepEqual(renderer, { sandboxed: true, preloads: 0, webviews: 0 });
}

/** Replaces the shell's way to the system browser with a list the test reads. */
async function stubBrowser(app: ElectronApplication) {
  await app.evaluate(({ shell }) => {
    const state = globalThis as { opened?: string[] };
    if (state.opened) return;
    const opened: string[] = (state.opened = []);
    shell.openExternal = async (url: string) => {
      opened.push(url);
    };
  });
}
const opened = (app: ElectronApplication) => app.evaluate(() => (globalThis as { opened?: string[] }).opened ?? []);

/** Outside web addresses, by navigation, window.open or a link, go to the system browser and leave the window where it
 *  was; other schemes, and an app's loopback origin in the main window, go nowhere. */
export async function checkWayOut(app: ElectronApplication, page: Page) {
  await stubBrowser(app);
  const at = page.url();
  const count = await windows(app);
  await page.evaluate(() => {
    location.href = 'https://example.com/navigated';
  });
  await page.evaluate(() => {
    window.open('https://example.com/opened');
    const link = Object.assign(document.createElement('a'), { href: 'https://example.com/link', target: '_blank' });
    document.body.append(link);
    link.click();
    link.remove();
  });
  await until(async () => (await opened(app)).length >= 3, 'the outside addresses in the browser');
  await page.evaluate(() => {
    window.open('file:///etc/hosts');
    window.open('skalet-test://elsewhere');
    location.href = 'http://127.0.0.1:9/another-loopback-origin';
  });
  await sleep(1000);
  const expected = ['https://example.com/link', 'https://example.com/navigated', 'https://example.com/opened'];
  assert.deepEqual([...(await opened(app))].sort(), expected, 'outside addresses only, each once');
  assert.equal(page.url(), at, 'the window stayed on the launcher');
  assert.equal(await windows(app), count, 'no window opened for any of them');
}

/** Where the main window shows the page of an app on this origin: its bounds, and whether it shows; null for none. */
export function pageIn(app: ElectronApplication, origin: string) {
  return app.evaluate(({ BrowserWindow, WebContentsView }, own) => {
    for (const window of BrowserWindow.getAllWindows())
      for (const child of window.contentView.children)
        if (child instanceof WebContentsView && child.webContents.getURL().startsWith(own + '/'))
          return { shown: child.getVisible(), bounds: child.getBounds(), content: window.getContentSize() };
    return null;
  }, origin);
}

/** An app's own page, opened from the launcher as a person opens an app: in the main window, in a page of its own on
 *  the app's loopback origin, with no window of its own. From that page too, an outside address goes to the system
 *  browser. */
export async function openApp(app: ElectronApplication, page: Page, address: string): Promise<Page> {
  const local = new URL(address);
  assert.equal(local.hostname, '127.0.0.1');
  assert.notEqual(local.origin, new URL(page.url()).origin, "the app's own origin");
  const count = await windows(app);
  const [shown] = await Promise.all([
    app.waitForEvent('window'),
    page.evaluate((to) => {
      window.open(to, '_blank');
    }, address),
  ]);
  await shown.waitForURL((url) => url.origin === local.origin, { timeout: 30_000 });
  await shown.waitForLoadState();
  assert.equal(await shown.title(), 'An app');
  assert.equal(await windows(app), count, 'no window of its own');
  assert.equal((await pageIn(app, local.origin))?.shown, true, 'the page shows in the main window');
  await stubBrowser(app);
  await shown.evaluate(() => {
    location.href = 'https://example.com/from-the-app';
  });
  await until(
    async () => (await opened(app)).some((url) => url === 'https://example.com/from-the-app'),
    "the app page's link in the browser",
  );
  assert.equal(new URL(shown.url()).origin, local.origin, 'the app page stayed on its page');
  return shown;
}

/** Camera, microphone, location and notifications are denied; fullscreen is allowed. */
export async function checkPermissions(app: ElectronApplication, page: Page) {
  const answers = await page.evaluate(async () => {
    const state = (name: string) =>
      navigator.permissions.query({ name: name as PermissionName }).then(
        (status) => status.state,
        () => 'unsupported',
      );
    const media = await navigator.mediaDevices.getUserMedia({ audio: true, video: true }).then(
      (stream) => {
        for (const track of stream.getTracks()) track.stop();
        return 'granted';
      },
      (error: Error) => error.name,
    );
    const position = await new Promise<string>((resolve) => {
      navigator.geolocation.getCurrentPosition(
        () => resolve('granted'),
        (error) => resolve(error.code === error.PERMISSION_DENIED ? 'denied' : `error ${error.code}`),
        { timeout: 5000 },
      );
    });
    return {
      camera: await state('camera'),
      microphone: await state('microphone'),
      geolocation: await state('geolocation'),
      notifications: await state('notifications'),
      media,
      position,
      notification: await Notification.requestPermission(),
    };
  });
  // A machine with no camera or microphone, as CI's, finds none before it asks: the page gets no stream either way.
  const { media, ...asked } = answers;
  assert.ok(media === 'NotAllowedError' || media === 'NotFoundError', 'media: ' + media);
  assert.deepEqual(asked, {
    camera: 'denied',
    microphone: 'denied',
    geolocation: 'denied',
    notifications: 'denied',
    position: 'denied',
    notification: 'denied',
  });
  const fullScreen = () =>
    app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows().some((w) => w.isFullScreen()));
  const entered = await page.evaluate(() =>
    document.documentElement.requestFullscreen().then(
      () => 'granted',
      (e: Error) => e.name,
    ),
  );
  assert.equal(entered, 'granted', 'fullscreen is allowed');
  await until(fullScreen, 'the window in fullscreen');
  await sleep(1000); // the system's own transition
  await page.evaluate(() => document.exitFullscreen());
  await until(async () => !(await fullScreen()), 'the window back from fullscreen');
}

/** Quits the shell as a person does, and waits until its process has ended. */
export async function quit(app: ElectronApplication) {
  const closed = app.waitForEvent('close', { timeout: 30_000 });
  await app
    .evaluate(({ app: electronApp }) => {
      setTimeout(() => electronApp.quit(), 50);
    })
    .catch(() => undefined);
  await closed;
}

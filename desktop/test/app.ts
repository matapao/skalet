// The desktop shell as a person meets it, run from desktop/ on the checkout's bin/skalet and driven by Playwright's
// Electron support. Every folder it writes is the test's own: Skalet's data and account folders (SKALET_DATA,
// SKALET_ACCOUNT_DIR) and the shell's profile (SKALET_DESKTOP_DATA). Its windows show on the screen while it runs:
//   go build -o bin/skalet ./cmd/skalet (in the repository), then pnpm build && pnpm test here
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { createInterface } from 'node:readline';
import { after, before, test } from 'node:test';
import { _electron as electron, type ElectronApplication, type Page } from 'playwright-core';
import { checkHardening, checkPermissions, checkWayOut, openApp, pageIn, quit } from './checks.js';
import { alive, claim, folders, launchEnv, processOf, removeFolders, serveApp, sleep, until } from './support.js';

const ELECTRON = createRequire(import.meta.url)('electron') as unknown as string;
const DESKTOP = path.join(import.meta.dirname, '..', '..');
const SKALET = path.join(DESKTOP, '..', 'bin', 'skalet');
const LAUNCHER_PAGE = /^http:\/\/127\.0\.0\.1:\d+\/$/;
const made = folders('skalet-desktop-app-');
const env = launchEnv(made);
const launch = () => electron.launch({ executablePath: ELECTRON, args: [DESKTOP, '--use-mock-keychain'], env });

let app: ElectronApplication;
let page: Page;
let appServer: Awaited<ReturnType<typeof serveApp>> | undefined;

/** Has the shell answer its questions as told (0: Quit, 1: Cancel), and note each one it asks. */
async function answerQuestions(answer: number) {
  await app.evaluate(({ dialog }, response) => {
    const state = globalThis as { asked?: string[] };
    const asked: string[] = (state.asked ??= []);
    Object.assign(dialog, {
      showMessageBox: async (...args: unknown[]) => {
        asked.push((args.at(-1) as { message: string }).message);
        return { response, checkboxChecked: false };
      },
    });
  }, answer);
}
const asked = () => app.evaluate(() => (globalThis as { asked?: string[] }).asked ?? []);

/** Has the launcher's health say that apps are busy, as Skalet does while apps report work in progress. */
async function reportBusy(busy: number) {
  await app.evaluate((_electron, count) => {
    const real = globalThis.fetch;
    globalThis.fetch = async (input, init) =>
      typeof input === 'string' && input.endsWith('/api/health') ? Response.json({ busy: count }) : real(input, init);
  }, busy);
}

before(async () => {
  if (!existsSync(SKALET))
    throw new Error(`No ${SKALET}: go build -o bin/skalet ./cmd/skalet in the repository first.`);
  appServer = await serveApp();
  app = await launch();
  page = await app.firstWindow();
  await page.waitForURL(LAUNCHER_PAGE, { timeout: 60_000 });
});
after(async () => {
  await app?.close().catch(() => undefined);
  await appServer?.close();
  removeFolders(made);
});

test('the main window shows the launcher of the Skalet the shell started, as `skalet serve --as-me` from bin/', async () => {
  const owner = await until(() => claim(made.data), "Skalet's claim on the data folder");
  assert.equal(page.url(), `http://127.0.0.1:${owner.port}/`);
  await page.locator('#version', { hasText: /^Skalet \d+\.\d+\.\d+/ }).waitFor();
  // --as-me: the person's choice, kept in the profile (support.ts), to run Skalet as themselves.
  const ran = { parent: app.process().pid, command: `${SKALET} serve --as-me` };
  assert.deepEqual(processOf(owner.pid), ran, 'the shell ran it');
});

test("the launcher's page has no Node (require and process are undefined), no Web Bluetooth, no <webview>, and a sandboxed renderer", async () => {
  await checkHardening(app, page, true);
});

test("outside addresses go to the system browser; other schemes, and an app's origin in the main window, are refused", async () => {
  await checkWayOut(app, page);
});

/** Has the shell answer as told (0: Leave, 1: Stay) when a page asks before it is left, and count the questions. */
async function answerLeaving(answer: number) {
  await app.evaluate(({ dialog }, response) => {
    const state = globalThis as { leaving?: number };
    state.leaving ??= 0;
    Object.assign(dialog, {
      showMessageBoxSync: () => {
        state.leaving = (state.leaving ?? 0) + 1;
        return response;
      },
    });
  }, answer);
}
const leavingAsked = () => app.evaluate(() => (globalThis as { leaving?: number }).leaving ?? 0);

/** The launcher's way to its pages, as the launcher's page calls it. */
function bridge(call: string, ...args: unknown[]) {
  return page.evaluate(
    ([name, values]) => Reflect.apply(Reflect.get(Reflect.get(window, 'skaletDesktop'), name), undefined, values),
    [call, args] as const,
  );
}

test("an app's page the launcher opens shows in the main window, on its loopback origin, hardened the same way", async () => {
  assert.ok(appServer);
  const origin = new URL(appServer.url).origin;
  const shown = await openApp(app, page, appServer.url);
  await checkHardening(app, shown);
  const told = await page.evaluate(
    () => new Promise((resolve) => Reflect.get(Reflect.get(window, 'skaletDesktop'), 'onPages')(resolve)),
  );
  const { open, shown: toldShown, tiles } = told as { open: unknown; shown: unknown; tiles: { panes: unknown[] } };
  assert.deepEqual(
    { open, shown: toldShown },
    { open: [{ origin, title: 'An app' }], shown: origin },
    'the launcher is told',
  );
  assert.deepEqual(
    tiles.panes.map((pane) => (pane as { origin: unknown }).origin),
    [origin],
    'one pane, which shows the page',
  );
  const top = await page.evaluate(() => Math.ceil(document.getElementById('top')?.getBoundingClientRect().bottom ?? 0));
  await until(async () => (await pageIn(app, origin))?.bounds.y === top, "the page below the launcher's bar");
  // The shell takes from the launcher only an app's page's origin and the room it says it takes in numbers.
  const before = await pageIn(app, origin);
  await bridge('inset', -5, Number.NaN);
  await bridge('close', 'https://example.com');
  await bridge('show', 'https://example.com');
  await until(
    async () => (await pageIn(app, origin))?.shown === false,
    'the launcher shown for an origin with no page',
  );
  await bridge('show', origin);
  await until(async () => (await pageIn(app, origin))?.shown === true, 'the page shown again');
  assert.deepEqual(await pageIn(app, origin), before, 'the page where it was');
  // The launcher's address, from the page, shows the launcher; the page stays.
  await shown.evaluate((to) => {
    location.href = to;
  }, page.url());
  await until(async () => (await pageIn(app, origin))?.shown === false, 'the launcher shown from the page');
  assert.equal(new URL(shown.url()).origin, origin, 'the page stayed on its origin');
});

test('the launcher, loaded again, is told the pages open; shift-click gives a page a window of its own; × closes it', async () => {
  assert.ok(appServer);
  const origin = new URL(appServer.url).origin;
  await page.reload();
  const bar = page.locator('#pages');
  await bar.getByRole('button', { name: 'An app', exact: true }).waitFor();
  assert.equal(await bar.locator('[aria-current=page]').textContent(), 'Apps', 'the launcher shows, the page aside');
  await page.evaluate((to) => {
    const link = Object.assign(document.createElement('a'), { id: 'own-window', href: to, target: '_blank' });
    link.textContent = 'An app';
    document.body.append(link);
  }, appServer.url);
  const [own] = await Promise.all([app.waitForEvent('window'), page.click('#own-window', { modifiers: ['Shift'] })]);
  await own.waitForURL((url) => url.origin === origin, { timeout: 30_000 });
  assert.equal(await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows().length), 2, 'its own window');
  await checkHardening(app, own);
  await own.close();
  await page.evaluate(() => document.getElementById('own-window')?.remove());
  // A page that asks before it is left closes as the person answers: Stay keeps it, Leave closes it.
  await bar.getByRole('button', { name: 'An app', exact: true }).click();
  await until(async () => (await pageIn(app, origin))?.shown === true, 'the page shown');
  const shown = app.windows().find((one) => one.url().startsWith(origin + '/'));
  assert.ok(shown);
  await shown.evaluate(() => addEventListener('beforeunload', (event) => event.preventDefault()));
  await answerLeaving(1);
  await bar.getByRole('button', { name: 'Close An app' }).click();
  await until(async () => (await leavingAsked()) === 1, 'the person asked');
  assert.equal((await pageIn(app, origin))?.shown, true, 'Stay keeps the page');
  await answerLeaving(0);
  await bar.getByRole('button', { name: 'Close An app' }).click();
  await until(async () => (await pageIn(app, origin)) === null, 'the page closed');
  assert.equal(await leavingAsked(), 2);
  await bar.waitFor({ state: 'hidden' });
});

test("a launcher page that has no bar of pages, as an older Skalet's, opens an app in a window of its own", async () => {
  assert.ok(appServer);
  const origin = new URL(appServer.url).origin;
  const launcher = page.url();
  await page.goto(new URL('/api/health', launcher).href);
  const [own] = await Promise.all([
    app.waitForEvent('window'),
    page.evaluate((to) => {
      window.open(to, '_blank');
    }, appServer.url),
  ]);
  await own.waitForURL((url) => url.origin === origin, { timeout: 30_000 });
  assert.equal(await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows().length), 2, 'its own window');
  assert.equal(await pageIn(app, origin), null, 'no page in the main window');
  await own.close();
  await page.goto(launcher);
  await page.locator('#version', { hasText: /^Skalet \d+/ }).waitFor();
});

test('pages get no permission but fullscreen', async () => {
  await checkPermissions(app, page);
});

test('a second launch shows the launcher window and starts nothing of its own', async () => {
  const launcherMinimized = () =>
    app.evaluate(
      ({ BrowserWindow }, url) =>
        BrowserWindow.getAllWindows()
          .find((w) => w.webContents.getURL() === url)
          ?.isMinimized(),
      page.url(),
    );
  await app.evaluate(
    ({ BrowserWindow }, url) =>
      BrowserWindow.getAllWindows()
        .find((w) => w.webContents.getURL() === url)
        ?.minimize(),
    page.url(),
  );
  await until(launcherMinimized, 'the launcher window minimized');
  const second = spawn(ELECTRON, [DESKTOP, '--use-mock-keychain'], { env, stdio: 'ignore' });
  const [code] = (await once(second, 'exit')) as [number | null];
  assert.equal(code, 0, 'the second launch quits');
  await until(async () => (await launcherMinimized()) === false, 'the launcher window shown again');
  assert.equal(await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows().length), 1, 'no other window');
});

test('while apps are busy, quitting asks first: Cancel keeps the shell and its Skalet, Quit stops them', async () => {
  const owner = claim(made.data);
  assert.ok(owner && alive(owner.pid));
  await answerQuestions(1);
  await reportBusy(2);
  await app.evaluate(({ app: electronApp }) => {
    setTimeout(() => electronApp.quit(), 50);
  });
  await until(async () => (await asked()).length === 1, 'the question');
  assert.deepEqual(await asked(), ['Apps are working. Quit anyway?']);
  await sleep(500);
  assert.ok(alive(owner.pid), 'Cancel: Skalet runs on');
  const shown = await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows().some((w) => w.isVisible()));
  assert.ok(app.process().exitCode === null && shown, 'and so does the shell, its window shown');
  await answerQuestions(0);
  await quit(app);
  assert.ok(!alive(owner.pid), 'Quit: Skalet ended with the shell');
  assert.equal(claim(made.data), undefined, 'it released the data folder, as a graceful stop does');
});

test('a Skalet that already owns the data folder is opened, and left running when the shell quits', async () => {
  const running = spawn(SKALET, ['serve', '--as-me'], { env, stdio: ['ignore', 'pipe', 'inherit'] });
  try {
    const first = await createInterface({ input: running.stdout })[Symbol.asyncIterator]().next();
    const { launcher } = JSON.parse(String(first.value)) as { launcher: string };
    app = await launch();
    page = await app.firstWindow();
    await page.waitForURL(launcher + '/', { timeout: 60_000 });
    await quit(app);
    assert.ok(running.pid && running.exitCode === null && alive(running.pid), 'the Skalet from the terminal goes on');
    assert.equal(claim(made.data)?.pid, running.pid);
  } finally {
    running.kill('SIGTERM');
    await until(() => running.exitCode !== null || running.signalCode !== null, 'the Skalet from the terminal to stop');
  }
});

test("Skalet's service, announced, is attached to, and left running when the shell quits", async () => {
  const own = {
    SKALET_DATA: path.join(made.root, 'service-data'),
    SKALET_ACCOUNT_DIR: path.join(made.root, 'service'),
  };
  const service = spawn(SKALET, ['serve', '--as-me', '--announce', made.announced, '--port', '0', '--door-port', '0'], {
    env: { ...env, ...own },
    stdio: ['ignore', 'pipe', 'inherit'],
  });
  // The person's own token, as skalet system install leaves it. A Skalet run as the person has no hash to prove
  // (service.test.ts proves one that has), so the shell attaches and sends it none.
  mkdirSync(made.account, { recursive: true });
  writeFileSync(path.join(made.account, 'owner-token'), 'a-test-owners-token\n', { mode: 0o600 });
  try {
    const first = await createInterface({ input: service.stdout })[Symbol.asyncIterator]().next();
    const { launcher } = JSON.parse(String(first.value)) as { launcher: string };
    await until(() => existsSync(made.announced), 'the service announcing its launcher');
    app = await launch();
    page = await app.firstWindow();
    await page.waitForURL(launcher + '/', { timeout: 60_000 });
    assert.equal(claim(made.data), undefined, 'the shell started no Skalet of its own');
    await quit(app);
    assert.ok(service.pid && service.exitCode === null && alive(service.pid), 'the service goes on');
  } finally {
    service.kill('SIGTERM');
    await until(() => service.exitCode !== null || service.signalCode !== null, 'the service to stop');
    rmSync(made.announced, { force: true });
    rmSync(path.join(made.account, 'owner-token'), { force: true });
  }
});

test('while no app is busy, quitting stops the Skalet the shell started without asking', async () => {
  app = await launch();
  page = await app.firstWindow();
  await page.waitForURL(LAUNCHER_PAGE, { timeout: 60_000 });
  const owner = await until(() => claim(made.data), "Skalet's claim on the data folder");
  await answerQuestions(1); // a question would be answered Cancel, and the shell would stay
  await quit(app);
  assert.ok(!alive(owner.pid), 'Skalet ended with the shell');
  assert.equal(claim(made.data), undefined, 'it released the data folder');
});

test('a SIGTERM to the shell quits it without asking, even while apps are busy, and stops its Skalet', async () => {
  app = await launch();
  page = await app.firstWindow();
  await page.waitForURL(LAUNCHER_PAGE, { timeout: 60_000 });
  const owner = await until(() => claim(made.data), "Skalet's claim on the data folder");
  await answerQuestions(1);
  await reportBusy(2);
  const closed = app.waitForEvent('close', { timeout: 30_000 });
  app.process().kill('SIGTERM');
  await closed;
  await until(() => !alive(owner.pid), 'Skalet to end with the shell');
  assert.equal(claim(made.data), undefined, 'it released the data folder');
});

// The page that finishes Skalet's install, with no choice made yet: its prompt stood in for (SKALET_DESKTOP_TEST_ELEVATE,
// from a checkout only), so it asks no one's password here.
const CHOICE = path.join(made.profile, 'skalet-user.json');
const asMe = () => writeFileSync(CHOICE, JSON.stringify({ choice: 'as-me', at: 'test' }));

test('with no choice made, the page asks to finish installing; a cancelled prompt says so; Not now runs Skalet as the person, and is kept', async () => {
  rmSync(CHOICE);
  try {
    app = await electron.launch({
      executablePath: ELECTRON,
      args: [DESKTOP, '--use-mock-keychain'],
      env: { ...env, SKALET_DESKTOP_TEST_ELEVATE: 'cancel' },
    });
    const finish = await app.firstWindow();
    await finish.locator('#install').waitFor();
    assert.equal(await finish.locator('#title').textContent(), 'Finish installing Skalet');
    assert.match((await finish.locator('#text').textContent()) ?? '', /a place of their own on this computer/);
    assert.match((await finish.locator('#later').textContent()) ?? '', /from the Skalet menu/);
    assert.equal(claim(made.data), undefined, 'no Skalet runs while the page asks');
    await checkHardening(app, finish);
    await finish.locator('#install').click();
    await finish.locator('#reason').waitFor();
    assert.equal(await finish.locator('#reason').textContent(), 'You cancelled the password prompt.');
    assert.ok(await finish.locator('#retry').isVisible(), 'Try again');
    const launcher = app.waitForEvent('window', { timeout: 60_000 });
    await finish.locator('#failed-not-now').click();
    page = await launcher;
    await page.waitForURL(LAUNCHER_PAGE, { timeout: 60_000 });
    assert.equal((JSON.parse(readFileSync(CHOICE, 'utf8')) as { choice: string }).choice, 'as-me', 'Not now is kept');
    const owner = await until(() => claim(made.data), "Skalet's claim on the data folder");
    assert.deepEqual(processOf(owner.pid), { parent: app.process().pid, command: `${SKALET} serve --as-me` });
    await quit(app);
  } finally {
    asMe();
  }
});

test('closing the page quits the shell, and starts no Skalet', async () => {
  rmSync(CHOICE);
  try {
    app = await launch();
    const finish = await app.firstWindow();
    await finish.locator('#install').waitFor();
    const closed = app.waitForEvent('close', { timeout: 30_000 });
    await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0]?.close());
    await closed;
    assert.equal(claim(made.data), undefined);
    assert.ok(!existsSync(CHOICE), 'and keeps no choice');
  } finally {
    asMe();
  }
});

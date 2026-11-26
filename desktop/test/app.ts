// The desktop shell as a person meets it, run from desktop/ on the checkout's bin/skalet and driven by Playwright's
// Electron support. Every folder it writes is the test's own: Skalet's data and account folders (SKALET_DATA,
// SKALET_ACCOUNT_DIR) and the shell's profile (SKALET_DESKTOP_DATA). Its windows show on the screen while it runs:
//   go build -o bin/skalet ./cmd/skalet (in the repository), then pnpm build && pnpm test here
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { existsSync } from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { createInterface } from 'node:readline';
import { after, before, test } from 'node:test';
import { _electron as electron, type ElectronApplication, type Page } from 'playwright-core';
import { checkHardening, checkPermissions, checkWayOut, openApp, quit } from './checks.js';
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

test('the main window shows the launcher of the Skalet the shell started, as `skalet serve` from bin/', async () => {
  const owner = await until(() => claim(made.data), "Skalet's claim on the data folder");
  assert.equal(page.url(), `http://127.0.0.1:${owner.port}/`);
  await page.locator('#version', { hasText: /^Skalet \d+\.\d+\.\d+/ }).waitFor();
  assert.deepEqual(processOf(owner.pid), { parent: app.process().pid, command: `${SKALET} serve` }, 'the shell ran it');
});

test("the launcher's page has no Node (require and process are undefined), no Web Bluetooth, no <webview>, and a sandboxed renderer", async () => {
  await checkHardening(app, page);
});

test("outside addresses go to the system browser; other schemes, and an app's origin in the main window, are refused", async () => {
  await checkWayOut(app, page);
});

test("an app's own page opens in a child window on its loopback origin, hardened the same way", async () => {
  assert.ok(appServer);
  const child = await openApp(app, page, appServer.url);
  await checkHardening(app, child);
  await child.close();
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
  const running = spawn(SKALET, ['serve'], { env, stdio: ['ignore', 'pipe', 'inherit'] });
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

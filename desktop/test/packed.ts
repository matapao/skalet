// The desktop shell as packed (scripts/pack.mjs), started from its bundle with folders of the test's own and driven by
// Playwright's Electron support. The bundle is signed, carries the skalet binary for this Mac and links to nothing
// outside itself, and its Electron still runs as Node, which Skalet runs Node apps on. Started, it runs the skalet
// inside the bundle, hardened as from desktop/, and stops it as it quits.
//   go build -o bin/skalet ./cmd/skalet (in the repository), then pnpm build && pnpm pack:app && pnpm test:packed here
import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { after, before, test } from 'node:test';
import { _electron as electron, type ElectronApplication, type Page } from 'playwright-core';
import { checkHardening, checkWayOut, openApp, quit } from './checks.js';
import { alive, claim, cleanEnv, folders, launchEnv, processOf, removeFolders, serveApp, until } from './support.js';

const DESKTOP = path.join(import.meta.dirname, '..', '..');
const REPO = path.join(DESKTOP, '..');
const BUNDLE = path.join(DESKTOP, 'out', process.arch === 'arm64' ? 'mac-arm64' : 'mac', 'Skalet.app');
const PROGRAM = path.join(BUNDLE, 'Contents', 'MacOS', 'Skalet');
const RESOURCES = path.join(BUNDLE, 'Contents', 'Resources');
const SKALET = path.join(RESOURCES, 'skalet', 'skalet');
const made = folders('skalet-desktop-packed-');

let app: ElectronApplication;
let page: Page;

before(async () => {
  if (process.platform !== 'darwin' || !fs.existsSync(PROGRAM))
    throw new Error(`No packed app at ${BUNDLE}: pnpm pack:app first.`);
  app = await electron.launch({ executablePath: PROGRAM, args: ['--use-mock-keychain'], env: launchEnv(made) });
  page = await app.firstWindow();
  await page.waitForURL(/^http:\/\/127\.0\.0\.1:\d+\/$/, { timeout: 60_000 });
});
after(async () => {
  await app?.close().catch(() => undefined);
  removeFolders(made);
});

test('the bundle is signed, carries the skalet for this Mac, and links to nothing outside it', () => {
  assert.equal(spawnSync('codesign', ['--verify', '--deep', '--strict', BUNDLE]).status, 0, 'valid as signed');
  // stage.mjs takes the binary built for the target, else the checkout's own.
  const goarch = process.arch === 'arm64' ? 'arm64' : 'amd64';
  const source = [`skalet-darwin-${goarch}`, 'skalet']
    .map((name) => path.join(REPO, 'bin', name))
    .find((file) => fs.existsSync(file));
  assert.ok(source && fs.readFileSync(SKALET).equals(fs.readFileSync(source)), `the bundle's skalet is ${source}`);
  assert.match(execFileSync(SKALET, ['version'], { encoding: 'utf8' }), /^\d+\.\d+\.\d+/, 'and it runs');
  const links = fs
    .readdirSync(RESOURCES, { recursive: true, withFileTypes: true })
    .filter((entry) => entry.isSymbolicLink())
    .map((entry) => path.join(entry.parentPath, entry.name))
    .filter((link) => !fs.existsSync(link) || !fs.realpathSync(link).startsWith(BUNDLE + path.sep));
  assert.deepEqual(links, [], 'no link out of the bundle');
  assert.ok(!fs.existsSync(path.join(RESOURCES, 'default_app.asar')), 'no Electron default app');
  for (const file of ['LICENSE.txt', 'LICENSE.electron.txt', 'LICENSES.chromium.html'])
    assert.ok(fs.existsSync(path.join(RESOURCES, file)), file);
});

test("the bundle's Electron runs as Node, as Skalet runs Node apps on it", () => {
  const node = execFileSync(PROGRAM, ['-e', 'process.stdout.write(process.versions.node)'], {
    env: { ...cleanEnv(), ELECTRON_RUN_AS_NODE: '1' },
    encoding: 'utf8',
  });
  assert.match(node, /^\d+\.\d+\.\d+$/);
});

test('started from its bundle, the shell opens the launcher of the skalet inside it', async () => {
  const owner = await until(() => claim(made.data), "Skalet's claim on the data folder");
  assert.equal(page.url(), `http://127.0.0.1:${owner.port}/`);
  await page.locator('#version', { hasText: /^Skalet \d+\.\d+\.\d+/ }).waitFor();
  // as the person chose (the as-me choice this run starts with), so serve says so at every start
  assert.deepEqual(
    processOf(owner.pid),
    { parent: app.process().pid, command: `${SKALET} serve --as-me` },
    "the bundle's",
  );
});

test('the packed shell is hardened as from desktop/', async () => {
  await checkHardening(app, page, true);
  await checkWayOut(app, page);
  const server = await serveApp();
  try {
    const child = await openApp(app, page, server.url);
    await checkHardening(app, child);
    await child.close();
  } finally {
    await server.close();
  }
});

test('quitting the packed shell stops its Skalet', async () => {
  const owner = claim(made.data);
  assert.ok(owner && alive(owner.pid));
  await quit(app);
  assert.ok(!alive(owner.pid), 'Skalet ended with the shell');
  assert.equal(claim(made.data), undefined, 'it released the data folder');
});

// A Skalet on another computer, as the shell shows it (remote.ts): run as `--connect=<destination>` with a stand-in for
// ssh (fake-ssh.ts) that serves SOCKS on this computer, and a second Skalet, from the checkout's bin/skalet, as the
// other computer's. The window is that Skalet's launcher, says whose it is, and its apps open in it; every request
// goes through the connection; quitting ends the connection and leaves that Skalet running.
import assert from 'node:assert/strict';
import { spawn, type ChildProcessWithoutNullStreams } from 'node:child_process';
import { readFileSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { createInterface } from 'node:readline';
import { after, before, test } from 'node:test';
import { pathToFileURL } from 'node:url';
import { _electron as electron, type ElectronApplication, type Page } from 'playwright-core';
import { checkHardening, pageIn, quit } from './checks.js';
import { alive, folders, launchEnv, removeFolders, until } from './support.js';

const ELECTRON = createRequire(import.meta.url)('electron') as unknown as string;
const DESKTOP = path.join(import.meta.dirname, '..', '..');
const SKALET = path.join(DESKTOP, '..', 'bin', 'skalet');
const EXAMPLE = path.join(DESKTOP, '..', 'examples', 'static-hello');
const made = folders('skalet-desktop-remote-');
const box = folders('skalet-desktop-box-');
const SSH = path.join(made.home, 'ssh');
const LOG = path.join(made.home, 'socks.log');
const PIDS = path.join(made.home, 'ssh.pid');

let other: ChildProcessWithoutNullStreams;
let launcher: string;
let app: ElectronApplication;
let page: Page;

/** The ports the connection carried a request to, by the stand-in's log. */
const carried = () => readFileSync(LOG, 'utf8').trim().split('\n');

before(async () => {
  const module = pathToFileURL(path.join(import.meta.dirname, 'fake-ssh.js')).href;
  writeFileSync(SSH, `#!${process.execPath}\nimport(${JSON.stringify(module)});\n`, { mode: 0o755 });
  writeFileSync(LOG, '');
  other = spawn(SKALET, ['serve', '--as-me', '--port', '0', '--door-port', '0'], {
    env: { ...launchEnv(box), SKALET_EXIT_WITH_STDIN: '1' },
  });
  launcher = (
    JSON.parse(
      await new Promise<string>((resolve) => createInterface({ input: other.stdout }).once('line', resolve)),
    ) as { launcher: string }
  ).launcher;
  const installed = await fetch(launcher + '/api/apps', {
    method: 'POST',
    headers: { origin: launcher, 'content-type': 'application/json' },
    body: JSON.stringify({ source: EXAMPLE }),
  });
  assert.equal(installed.status, 201, await installed.text());
  app = await electron.launch({
    executablePath: ELECTRON,
    args: [DESKTOP, '--use-mock-keychain', '--connect=tester@box'],
    env: {
      ...launchEnv(made),
      SKALET_SSH: SSH,
      FAKE_SKALET_ADDRESS: launcher,
      FAKE_SOCKS_LOG: LOG,
      FAKE_SSH_PID: PIDS,
    },
  });
  page = await app.firstWindow();
  await page.waitForURL(launcher + '/', { timeout: 60_000 });
});
after(async () => {
  await app?.close().catch(() => undefined);
  other?.stdin.end();
  removeFolders(made);
  removeFolders(box);
});

test("the window is the other computer's Skalet, says whose it is, and reaches it only through the connection", async () => {
  await page.locator('.tile[data-app=static-hello]').waitFor();
  const title = await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0]?.getTitle());
  assert.equal(title, 'Skalet · tester@box');
  assert.ok(carried().includes(new URL(launcher).host), 'the launcher, through the connection');
  await checkHardening(app, page, true);
});

test('its apps open in the window, through the connection too', async () => {
  const tile = page.locator('.tile[data-app=static-hello] a.tile-open');
  const origin = new URL((await tile.getAttribute('href')) ?? '').origin;
  await Promise.all([app.waitForEvent('window'), tile.click()]);
  await until(async () => (await pageIn(app, origin))?.shown === true, 'the app shown');
  assert.ok(carried().includes(new URL(origin).host), "the app's page, through the connection");
});

test('quitting ends the connection, and leaves the Skalet on the other computer running', async () => {
  const pids = readFileSync(PIDS, 'utf8').trim().split('\n').map(Number);
  const proxy = pids.at(-1) ?? 0;
  assert.ok(alive(proxy), 'the connection is open');
  await quit(app);
  await until(() => !alive(proxy), 'the connection ended');
  const health = await fetch(launcher + '/api/health');
  assert.equal(health.status, 200, 'that Skalet runs on');
});

// The launcher's page as the shell shows it: the Sessions button at the top right, each session's thread, and the
// suggestions at the bottom, which the owner turns on. Run as app.ts is, on the checkout's bin/skalet and examples/.
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import path from 'node:path';
import { after, before, test } from 'node:test';
import { _electron as electron, type ElectronApplication, type Page } from 'playwright-core';
import { quit } from './checks.js';
import { folders, launchEnv, removeFolders } from './support.js';

const ELECTRON = createRequire(import.meta.url)('electron') as unknown as string;
const DESKTOP = path.join(import.meta.dirname, '..', '..');
const EXAMPLE = path.join(DESKTOP, '..', 'examples', 'static-hello');
const made = folders('skalet-desktop-launcher-');

let app: ElectronApplication;
let page: Page;

before(async () => {
  app = await electron.launch({ executablePath: ELECTRON, args: [DESKTOP, '--use-mock-keychain'], env: launchEnv(made) });
  page = await app.firstWindow();
  await page.waitForURL(/^http:\/\/127\.0\.0\.1:\d+\/$/, { timeout: 60_000 });
  const launcher = new URL(page.url()).origin;
  const installed = await fetch(launcher + '/api/apps', {
    method: 'POST',
    headers: { origin: launcher, 'content-type': 'application/json' },
    body: JSON.stringify({ source: EXAMPLE }),
  });
  assert.equal(installed.status, 201, await installed.text());
  await page.reload();
  await page.locator('.apps li', { hasText: 'Static hello' }).waitFor();
});
after(async () => {
  if (app) await quit(app);
  removeFolders(made);
});

test('suggestions are off until the owner turns them on', async () => {
  assert.equal(await page.locator('#suggestions').isHidden(), true);
});

test('the Sessions button lists Skalet and each app, and a thread opens in the panel and stays open', async () => {
  const panel = page.locator('#sessions');
  await page.click('#sessions-button');
  await page.locator('.session', { hasText: 'Skalet' }).waitFor();
  assert.equal(await page.getAttribute('#sessions-button', 'aria-expanded'), 'true');
  await page.click('.session:has-text("Static hello")');
  await panel.locator('.thread', { hasText: 'Installed Static hello 0.1.0.' }).waitFor();
  assert.equal(await panel.isVisible(), true, 'opening a thread keeps the panel open');
  await page.click('text=← All sessions');
  await panel.locator('.session', { hasText: 'Static hello' }).waitFor();
  assert.equal(await panel.isVisible(), true, 'and so does going back');
  await page.keyboard.press('Escape');
  await panel.waitFor({ state: 'hidden' });
  assert.equal(await page.getAttribute('#sessions-button', 'aria-expanded'), 'false');
});

test("the panel's switch turns the suggestions on; one is put aside with ×, and a click outside closes the panel", async () => {
  const panel = page.locator('#sessions');
  await page.click('#sessions-button');
  await page.check('#suggestions-on');
  const suggestion = page.locator('.suggestion', { hasText: 'Guests on this network could open Static hello.' });
  await suggestion.waitFor();
  assert.equal(await suggestion.locator('button', { hasText: 'Let them in' }).isVisible(), true);
  await page.mouse.click(10, 300);
  await panel.waitFor({ state: 'hidden' });
  await suggestion.locator('button[aria-label="Put this suggestion aside"]').click();
  await page.locator('#suggestions').waitFor({ state: 'hidden' });
});

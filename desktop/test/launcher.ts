// The launcher's page as the shell shows it: the apps as boxes; the sidebar, with Skalet's thread where the owner asks
// for things and every app's session; the settings, with the suggestions' switch and the harnesses' sign-ins. Run as
// app.ts is, on the checkout's bin/skalet and examples/.
import assert from 'node:assert/strict';
import { mkdirSync, writeFileSync } from 'node:fs';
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
// A fake Claude Code where its installer puts it, in the test's own home: it signs in with the code its page shows.
const FAKE_CLAUDE = `#!/bin/sh
case "$*" in
"--version") echo "2.1.0 (Claude Code)" ;;
"auth status --json") if [ -f "$CLAUDE_CONFIG_DIR/signed-in" ]; then echo '{"loggedIn": true}'; else echo '{"loggedIn": false}'; exit 1; fi ;;
"auth login --claudeai") echo "Opening https://claude.ai/oauth/authorize?code=true&state=fake"; read code
  if [ "$code" = "the-code" ]; then touch "$CLAUDE_CONFIG_DIR/signed-in"; exit 0; fi; exit 1 ;;
esac
`;

let app: ElectronApplication;
let page: Page;

before(async () => {
  mkdirSync(path.join(made.home, '.local', 'bin'), { recursive: true });
  writeFileSync(path.join(made.home, '.local', 'bin', 'claude'), FAKE_CLAUDE, { mode: 0o700 });
  app = await electron.launch({
    executablePath: ELECTRON,
    args: [DESKTOP, '--use-mock-keychain'],
    env: launchEnv(made),
  });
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
  await page.locator('.tile[data-app=static-hello]').waitFor();
});
after(async () => {
  if (app) await quit(app);
  removeFolders(made);
});

test('each app is a box that opens it on its own origin; its actions are behind ⋯, and a box adds one', async () => {
  const tile = page.locator('.tile[data-app=static-hello]');
  const href = await tile.locator('a.tile-open').getAttribute('href');
  assert.match(href ?? '', /^http:\/\/127\.0\.0\.1:\d+$/);
  assert.notEqual(new URL(href ?? '').origin, new URL(page.url()).origin);
  await tile.hover();
  await tile.getByRole('button', { name: 'More for Static hello' }).click();
  await tile.getByRole('menuitem', { name: 'Remove…' }).waitFor();
  await page.keyboard.press('Escape');
  await tile.getByRole('menu').waitFor({ state: 'detached' });
  await page.getByRole('button', { name: 'Add an app' }).click();
  await page.locator('#add[open]').waitFor();
  await page.keyboard.press('Escape');
  await page.locator('#add[open]').waitFor({ state: 'detached' });
});

test('suggestions are off until the owner turns them on', async () => {
  assert.equal(await page.locator('#suggestions').isHidden(), true);
});

test("the sidebar opens on Skalet's thread, where the owner asks; every app's session has its thread", async () => {
  const sidebar = page.locator('#sidebar');
  await page.click('#sidebar-button');
  await sidebar.locator('h2', { hasText: 'Skalet' }).waitFor();
  assert.equal(await page.getAttribute('#sidebar-button', 'aria-expanded'), 'true');
  await page.fill('#ask', 'help');
  await page.press('#ask', 'Enter');
  await sidebar
    .locator('.message[data-role=assistant]', { hasText: 'I can open, start, stop and restart an app' })
    .waitFor();
  await sidebar.getByRole('button', { name: 'All sessions' }).click();
  await sidebar.locator('.side-task', { hasText: 'Static hello' }).click();
  await sidebar.locator('.side-thread', { hasText: 'Installed Static hello 0.1.0.' }).waitFor();
  assert.equal(await sidebar.isVisible(), true, 'opening a thread keeps the sidebar open');
  // Escape goes back from a thread to the sessions, then closes the sidebar.
  await page.keyboard.press('Escape');
  await sidebar.locator('.side-task', { hasText: 'Static hello' }).waitFor();
  await page.keyboard.press('Escape');
  await sidebar.waitFor({ state: 'hidden' });
  assert.equal(await page.getAttribute('#sidebar-button', 'aria-expanded'), 'false');
});

test("the settings' switch turns the suggestions on, and one is put aside with ×", async () => {
  await page.click('#settings-button');
  await page.check('#suggestions-on');
  await page.keyboard.press('Escape');
  const suggestion = page.locator('.suggestion', { hasText: 'Guests on this network could open Static hello.' });
  await suggestion.waitFor();
  assert.equal(await suggestion.locator('button', { hasText: 'Let them in' }).isVisible(), true);
  await suggestion.locator('button[aria-label="Put this suggestion aside"]').click();
  await page.locator('#suggestions').waitFor({ state: 'hidden' });
});

test('the owner signs in to a harness in the settings, with the code its page shows', async () => {
  await page.click('#settings-button');
  const row = page.locator('#harness-claude-code');
  await row.getByText('Not signed in.').waitFor();
  await row.getByRole('button', { name: 'Sign in', exact: true }).click();
  const link = row.getByRole('link', { name: 'its page' });
  await link.waitFor();
  assert.equal(await link.getAttribute('href'), 'https://claude.ai/oauth/authorize?code=true&state=fake');
  await row.getByLabel('If the page shows a code, paste it here:').fill('the-code');
  await row.getByRole('button', { name: 'Send' }).click();
  await row.getByText('Signed in.').waitFor();
  await page.keyboard.press('Escape');
});

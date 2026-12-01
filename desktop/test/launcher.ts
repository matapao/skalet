// The launcher's page as the shell shows it: the apps as boxes, which open in the same window below its bar; the
// sidebar, with Skalet's thread where the owner asks for things and every app's session; the settings, with the
// suggestions' switch and the runtimes' sign-ins. Run as app.ts is, on the checkout's bin/skalet and examples/.
import assert from 'node:assert/strict';
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { after, before, test } from 'node:test';
import { _electron as electron, type ElectronApplication, type Page } from 'playwright-core';
import { pageIn, quit } from './checks.js';
import { folders, launchEnv, removeFolders, until } from './support.js';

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

test("an app opens below Skalet's bar, in the same window: the bar lists it, Apps shows the boxes, and × closes it", async () => {
  const tile = page.locator('.tile[data-app=static-hello] a.tile-open');
  const origin = new URL((await tile.getAttribute('href')) ?? '').origin;
  const [shown] = await Promise.all([app.waitForEvent('window'), tile.click()]);
  await shown.waitForURL((url) => url.origin === origin, { timeout: 30_000 });
  const bar = page.locator('#pages');
  const chip = bar.getByRole('button', { name: 'Static hello', exact: true });
  await bar.locator('[aria-current=page]', { hasText: 'Static hello' }).waitFor();
  assert.equal(await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows().length), 1, 'no other window');
  const top = await page.evaluate(() => Math.ceil(document.getElementById('top')?.getBoundingClientRect().bottom ?? 0));
  await until(async () => (await pageIn(app, origin))?.bounds.y === top, 'the page below the bar');
  const placed = await pageIn(app, origin);
  const [width = 0, height = 0] = placed?.content ?? [];
  assert.deepEqual(placed?.bounds, { x: 0, y: top, width, height: height - top }, 'the rest of the window');

  // Apps shows the boxes again, and the box shows the page as it was left.
  await shown.evaluate(() => Reflect.set(window, 'kept', 'here'));
  await bar.getByRole('button', { name: 'Apps', exact: true }).click();
  await until(async () => (await pageIn(app, origin))?.shown === false, 'the boxes shown');
  await tile.click();
  await until(async () => (await pageIn(app, origin))?.shown === true, 'the page shown again');
  assert.equal(await shown.evaluate(() => Reflect.get(window, 'kept')), 'here', 'the same page, not opened again');
  await bar.getByRole('button', { name: 'Apps', exact: true }).click();
  await chip.click();
  await until(async () => (await pageIn(app, origin))?.shown === true, 'the page shown from the bar');

  // The sidebar opens beside the page, and a dialog of the launcher's shows over the launcher, the page aside.
  await page.click('#sidebar-button');
  const side = await page.evaluate(() => document.getElementById('sidebar')?.offsetWidth ?? 0);
  await until(async () => (await pageIn(app, origin))?.bounds.width === width - side, 'the page beside the sidebar');
  await page.getByRole('button', { name: 'Close the sidebar' }).click();
  await until(async () => (await pageIn(app, origin))?.bounds.width === width, 'the page as wide as the window');
  await page.click('#settings-button');
  await until(async () => (await pageIn(app, origin))?.shown === false, 'the page aside for the settings');
  await page.keyboard.press('Escape');
  await until(async () => (await pageIn(app, origin))?.shown === true, 'the page back once they close');

  // × closes it; shift-click opens it in a window of its own.
  await bar.getByRole('button', { name: 'Close Static hello' }).click();
  await until(async () => (await pageIn(app, origin)) === null, 'the page closed');
  await bar.waitFor({ state: 'hidden' });
  const [own] = await Promise.all([app.waitForEvent('window'), tile.click({ modifiers: ['Shift'] })]);
  await own.waitForURL((url) => url.origin === origin, { timeout: 30_000 });
  assert.equal(
    await app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows().length),
    2,
    'a window of its own',
  );
  await own.close();
});

test("pages tile as a terminal's panes: split right, a thin line between, beside the sidebar, resized and closed", async () => {
  const launcher = new URL(page.url()).origin;
  const added = await fetch(launcher + '/api/apps', {
    method: 'POST',
    headers: { origin: launcher, 'content-type': 'application/json' },
    body: JSON.stringify({ source: path.join(DESKTOP, '..', 'examples', 'shared-notes') }),
  });
  assert.equal(added.status, 201, await added.text());
  await page.reload();
  const hello = page.locator('.tile[data-app=static-hello] a.tile-open');
  const notes = page.locator('.tile[data-app=shared-notes] a.tile-open');
  await notes.waitFor();
  const first = new URL((await hello.getAttribute('href')) ?? '').origin;
  const second = new URL((await notes.getAttribute('href')) ?? '').origin;
  const bar = page.locator('#pages');

  // Opened one after the other, the second shows in the focused pane, and the first stays open in the bar.
  await Promise.all([app.waitForEvent('window'), hello.click()]);
  await until(async () => (await pageIn(app, first))?.shown === true, 'the first page');
  await bar.getByRole('button', { name: 'Apps', exact: true }).click();
  await Promise.all([app.waitForEvent('window'), notes.click()]);
  await until(async () => (await pageIn(app, second))?.shown === true, 'the second page');
  assert.equal((await pageIn(app, first))?.shown, false, 'in the same pane, the first aside');

  // Split right with the first, as its tab's menu does: from the single setup, which shows one page at a time, the
  // multi one shows, the single one's page and the first side by side, a gap of five pixels between, filling the room.
  await page.evaluate(
    (origin) =>
      Reflect.apply(Reflect.get(Reflect.get(window, 'skaletDesktop'), 'tiles'), undefined, [
        { do: 'split', side: 'right', origin },
      ]),
    first,
  );
  await until(async () => (await pageIn(app, first))?.shown === true, 'both pages shown');
  const top = await page.evaluate(() => Math.ceil(document.getElementById('top')?.getBoundingClientRect().bottom ?? 0));
  const sideBySide = async (right: number) => {
    const left = await pageIn(app, second);
    const other = await pageIn(app, first);
    if (!left?.shown || !other?.shown) return false;
    const [width = 0, height = 0] = left.content;
    const a = left.bounds;
    const b = other.bounds;
    return (
      a.x === 0 &&
      a.y === top &&
      b.y === top &&
      a.height === height - top &&
      b.height === a.height &&
      b.x === a.x + a.width + 5 &&
      b.x + b.width === width - right &&
      Math.abs(a.width - b.width) <= 1
    );
  };
  await until(() => sideBySide(0), 'two panes side by side, five pixels apart');
  const line = page.locator('#stage .split-line');
  assert.equal(await line.count(), 1, 'one line between them');
  const gap = await line.boundingBox();
  const left = (await pageIn(app, second))?.bounds;
  assert.deepEqual(
    { x: gap?.x, width: gap?.width },
    { x: (left?.x ?? 0) + (left?.width ?? 0), width: 5 },
    'the line in the gap between the panes',
  );

  // The sidebar opens beside both, and they make room for it, evenly.
  await page.click('#sidebar-button');
  const side = await page.evaluate(() => document.getElementById('sidebar')?.offsetWidth ?? 0);
  await until(() => sideBySide(side), 'both panes beside the sidebar');
  await page.getByRole('button', { name: 'Close the sidebar' }).click();
  await until(() => sideBySide(0), 'both panes across the window again');

  // The line, dragged, resizes the panes; double-clicked, evens them out.
  const before = (await pageIn(app, second))?.bounds.width ?? 0;
  const at = (await line.boundingBox()) ?? { x: 0, y: 0, width: 0, height: 0 };
  await page.mouse.move(at.x + at.width / 2, at.y + at.height / 2);
  await page.mouse.down();
  await page.mouse.move(at.x + at.width / 2 + 100, at.y + at.height / 2, { steps: 5 });
  await page.mouse.up();
  await until(
    async () => Math.abs(((await pageIn(app, second))?.bounds.width ?? 0) - (before + 100)) <= 2,
    'the left pane a hundred pixels wider',
  );
  await line.dblclick();
  await until(() => sideBySide(0), 'the panes even again');

  // The View menu's Close Pane closes the focused pane, the new one: the other takes the room, and the page stays open.
  await app.evaluate(({ Menu }) => Menu.getApplicationMenu()?.getMenuItemById('close-pane')?.click());
  await until(async () => (await pageIn(app, first))?.shown === false, 'the pane closed');
  const [width = 0, height = 0] = (await pageIn(app, second))?.content ?? [];
  assert.deepEqual((await pageIn(app, second))?.bounds, { x: 0, y: top, width, height: height - top });
  assert.equal(await line.count(), 0, 'no line with one pane');

  // The setups are kept in the shell's profile for the next start: the multi one shown, its pane the second's.
  const setupsFile = path.join(made.profile, 'skalet-setups.json');
  await until(() => existsSync(setupsFile), 'the setups kept');
  const kept = JSON.parse(readFileSync(setupsFile, 'utf8')) as {
    version: number;
    setups: { current: string; list: { name: string; tiles: { root: { kind: string; origin: string } } }[] };
  };
  const multi = kept.setups.list[1];
  assert.deepEqual(
    [kept.version, kept.setups.current, multi?.name, multi?.tiles.root.kind, multi?.tiles.root.origin],
    [1, 'w2', 'Multi', 'pane', second],
  );

  // Two setups, a dot each beside the bar, the one shown filled; Cmd/Ctrl+1 (the View menu's item) shows the single
  // one, its one page across the room, and Next Setup the multi one again, its panes as they were.
  await page.evaluate(
    (origin) =>
      Reflect.apply(Reflect.get(Reflect.get(window, 'skaletDesktop'), 'tiles'), undefined, [
        { do: 'split', side: 'right', origin },
      ]),
    first,
  );
  await until(() => sideBySide(0), 'two panes again');
  const dots = page.locator('#top .setup-dot');
  assert.equal(await dots.count(), 2);
  assert.equal(await dots.nth(1).getAttribute('aria-pressed'), 'true', 'the multi one shown');
  const menu = (id: string) =>
    app.evaluate(({ Menu }, item) => Menu.getApplicationMenu()?.getMenuItemById(item)?.click(), id);
  await menu('setup-1');
  await until(async () => (await pageIn(app, first))?.shown === false, 'the single setup: one page');
  const alone = await pageIn(app, second);
  assert.deepEqual(alone?.bounds, { x: 0, y: top, width: alone?.content[0], height: (alone?.content[1] ?? 0) - top });
  assert.equal(await dots.nth(0).getAttribute('aria-pressed'), 'true');
  await menu('setup-next');
  await until(() => sideBySide(0), 'the multi setup again, as it was');

  // Kept here, the first's pane is its place: its page closed, the pane stays with the app's icon and name, which
  // open it there again.
  await page.evaluate(
    (url) =>
      Reflect.apply(Reflect.get(Reflect.get(window, 'skaletDesktop'), 'tiles'), undefined, [{ do: 'keep', url }]),
    first + '/',
  );
  await bar.getByRole('button', { name: 'Close Static hello' }).click();
  await until(async () => (await pageIn(app, first)) === null, 'its page closed');
  const placed = page.locator('#stage .split-place-app');
  await placed.waitFor();
  assert.equal((await placed.textContent())?.trim(), 'Static hello');
  assert.equal(await placed.locator('.tile-icon').count(), 1, "the app's icon");
  await Promise.all([app.waitForEvent('window'), placed.click()]);
  await until(() => sideBySide(0), 'the app in its place again');

  // At the bottom, the bar of open apps is a dock, and the panes stop above it; back at the top, as before.
  await menu('bar-bottom');
  const dock = page.locator('#dock');
  await dock.locator('#pages').waitFor();
  // The bar at the top keeps the name, the setups and the buttons; the panes start below it and stop above the dock.
  const room = () =>
    page.evaluate(() => ({
      top: Math.ceil(document.getElementById('top')?.getBoundingClientRect().bottom ?? 0),
      dock: Math.ceil(document.getElementById('dock')?.getBoundingClientRect().top ?? 0),
    }));
  await until(async () => {
    const left = await pageIn(app, second);
    const { top: below, dock: above } = await room();
    return left !== null && left.bounds.y === below && Math.abs(left.bounds.y + left.bounds.height - above) <= 1;
  }, 'the panes between the bar and the dock');
  await menu('bar-top');
  await page.locator('#top #pages').waitFor();
  await until(() => sideBySide(0), 'the panes to the bottom again');

  for (const name of ['Static hello', 'Shared notes']) await bar.getByRole('button', { name: 'Close ' + name }).click();
  await bar.waitFor({ state: 'hidden' });
  // The steps after this one have the one app they started with.
  const removed = await fetch(launcher + '/api/apps/shared-notes', { method: 'DELETE', headers: { origin: launcher } });
  assert.ok(removed.ok, await removed.text());
  await page.reload();
  await notes.waitFor({ state: 'detached' });
});

test('suggestions are on: Skalet’s own shows at the bottom, here the network’s for an app with guests', async () => {
  await page.locator('.suggestion', { hasText: 'Guests on this network could open Static hello.' }).waitFor();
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

test("the settings' switches turn Skalet's own suggestions off and on, and one is put aside with ×", async () => {
  await page.click('#settings-button');
  await page.locator('#suggestions-static-hello').waitFor();
  await page.uncheck('#suggestions-skalet');
  await page.locator('#suggestions').waitFor({ state: 'hidden' });
  await page.check('#suggestions-skalet');
  await page.keyboard.press('Escape');
  const suggestion = page.locator('.suggestion', { hasText: 'Guests on this network could open Static hello.' });
  await suggestion.waitFor();
  assert.equal(await suggestion.locator('button', { hasText: 'Let them in' }).isVisible(), true);
  await suggestion.locator('button[aria-label="Put this suggestion aside"]').click();
  await page.locator('#suggestions').waitFor({ state: 'hidden' });
});

test('the owner signs in to a runtime in the settings, with the code its page shows', async () => {
  await page.click('#settings-button');
  const row = page.locator('#runtime-claude-code');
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

test('with no apps, the suggestion adds one: its button opens the box that does', async () => {
  const launcher = new URL(page.url()).origin;
  const removed = await fetch(launcher + '/api/apps/static-hello', { method: 'DELETE', headers: { origin: launcher } });
  assert.ok(removed.ok, await removed.text());
  await page.reload();
  const suggestion = page.locator('.suggestion', { hasText: 'Skalet has no apps yet.' });
  await suggestion.waitFor();
  await suggestion.getByRole('button', { name: 'Add an app' }).click();
  await page.locator('#add[open]').waitFor();
  await page.keyboard.press('Escape');
  await page.locator('#add[open]').waitFor({ state: 'detached' });
  assert.equal(await page.title(), 'Skalet', 'the title names Skalet, not the device');
});

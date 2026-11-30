// The page that finishes Skalet's install (finish.ts, finish-page.ts): its words in each state, never a technical one,
// and the steps from [Install] to a Skalet the shell is attached to, with the prompt, Skalet's boot and the clock stood
// in for; and the page itself, which runs no script.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Outcome } from '../src/elevate.js';
import { FINISH_BUTTONS, FINISH_POLICY, finishAddress, finishPage } from '../src/finish-page.js';
import {
  askView,
  failedView,
  progressView,
  runInstall,
  UNINSTALL_QUESTION,
  uninstalledMessage,
  waitingView,
  type View,
} from '../src/finish.js';

const TECHNICAL = /\b(OS user|users?|service|daemon|account|terminal|sudo|administrator|command)\b/i;

/** Every word a view shows the person. */
function words(view: View): string {
  return Object.values(view)
    .flatMap((value: unknown) => (Array.isArray(value) ? value.map((step: { label: string }) => step.label) : [value]))
    .join(' ');
}

test('the page asks to finish installing Skalet, in plain words, and says what Not now means', () => {
  const offer =
    'Skalet gives your apps a place of their own on this computer, away from your files. Finishing the install asks ' +
    'for your password once.';
  assert.deepEqual(askView('fresh'), {
    state: 'ask',
    title: 'Finish installing Skalet',
    text: offer,
    later: 'Skalet then runs with your own access, and you can finish installing any time from the Skalet menu.',
  });
  assert.equal(askView('menu').text, offer);
  assert.equal(askView('not-yours').text, `Skalet is installed on this computer, but not for you yet. ${offer}`);
  assert.equal(askView('unfinished').text, `Skalet on this computer needs to finish installing. ${offer}`);
  assert.deepEqual(waitingView('darwin'), {
    state: 'waiting',
    title: 'Finish installing Skalet',
    text: 'Finish in the Installer window.',
  });
  assert.equal(waitingView('win32').text, 'Confirm in the window that asks for your password.');
  assert.equal(waitingView('linux', true).title, 'Uninstall Skalet');
  assert.deepEqual(progressView(2), {
    state: 'progress',
    title: 'Finish installing Skalet',
    steps: [
      { label: 'Installing', done: true },
      { label: 'Starting Skalet', done: true },
      { label: 'Ready', done: false },
    ],
  });
  assert.deepEqual(failedView('Why.'), {
    state: 'failed',
    title: 'Finish installing Skalet',
    reason: 'Why.',
    detail: '',
  });
  assert.equal(uninstalledMessage('darwin'), 'Skalet is uninstalled. You can move the app to the Trash.');
  assert.equal(uninstalledMessage('win32'), 'Skalet is uninstalled. You can delete the app now.');
  assert.equal(UNINSTALL_QUESTION.checkboxLabel, "Also delete the apps' data and sign-ins");
  const views = [
    ...(['fresh', 'menu', 'not-yours', 'unfinished'] as const).map((why) => askView(why)),
    waitingView('darwin'),
    waitingView('linux', true),
    progressView(3),
  ];
  for (const view of views) assert.doesNotMatch(words(view), TECHNICAL, words(view));
  const question = Object.values(UNINSTALL_QUESTION).flat().join(' ');
  assert.doesNotMatch(question + uninstalledMessage('darwin') + uninstalledMessage('linux'), TECHNICAL);
});

test('the page runs no script: its preload shows each state, and its buttons are the ones the preload wires', () => {
  const page = finishPage();
  assert.ok(page.includes(`<meta http-equiv="Content-Security-Policy" content="${FINISH_POLICY}">`));
  assert.match(FINISH_POLICY, /default-src 'none'/);
  assert.doesNotMatch(FINISH_POLICY, /script-src/);
  assert.doesNotMatch(page, /<script/i);
  for (const state of ['ask', 'waiting', 'progress', 'failed'])
    assert.ok(page.includes(`<section data-state="${state}">`));
  for (const id of Object.keys(FINISH_BUTTONS)) assert.ok(page.includes(`id="${id}"`), id);
  assert.match(page, />Install<\/button>/);
  assert.match(page, />Not now<\/button>/);
  assert.match(page, />Try again<\/button>/);
  assert.doesNotMatch(page, />Quit</, 'closing the window quits');
  assert.equal(decodeURIComponent(finishAddress().slice('data:text/html;charset=utf-8,'.length)), page);
});

/** runInstall with its prompt, Skalet's boots and the clock stood in for: boots are what boot() answers in turn,
 *  the last one again after them. */
function install(outcome: Promise<Outcome>, boots: (string | undefined)[], attached = true) {
  const shown: View[] = [];
  let clock = 0;
  let asked = 0;
  const run = runInstall(
    {
      elevate: () => outcome,
      boot: async () => boots[Math.min(asked++, boots.length - 1)],
      attach: async () => attached,
      show: (view) => shown.push(view),
      wait: async (ms) => {
        clock += ms;
      },
      now: () => clock,
      pollMs: 500,
      startMs: 5000,
    },
    'darwin',
  );
  return { run, shown, clock: () => clock };
}

const steps = (view: View | undefined) =>
  view?.state === 'progress' ? view.steps.map((step) => step.done) : view?.state;

test('Install: the prompt, then Skalet under a boot of its own, then attached: the checklist ticks each step', async () => {
  const { run, shown } = install(Promise.resolve({ kind: 'done' }), [undefined, undefined, 'b1']);
  assert.equal(await run, true);
  assert.deepEqual(shown.map(steps), ['waiting', [true, false, false], [true, true, false], [true, true, true]]);
  assert.deepEqual(shown[0], waitingView('darwin'));
});

test("a Skalet that answers with a new boot goes on without waiting for Installer's window to close", async () => {
  const { run, shown } = install(new Promise<Outcome>(() => undefined), ['old', 'old', 'new']);
  assert.equal(await run, true);
  assert.deepEqual(shown.map(steps).at(-1), [true, true, true]);
});

test("a prompt cancelled or failed shows why, with the log's reason as its detail", async () => {
  const cancelled = install(Promise.resolve({ kind: 'cancelled', reason: 'You cancelled the password prompt.' }), [
    undefined,
  ]);
  assert.equal(await cancelled.run, false);
  assert.deepEqual(cancelled.shown.at(-1), failedView('You cancelled the password prompt.'));
  const failed = install(
    Promise.resolve({ kind: 'failed', reason: "Skalet couldn't finish installing.", detail: 'no room' }),
    [undefined],
  );
  assert.equal(await failed.run, false);
  assert.deepEqual(failed.shown.at(-1), failedView("Skalet couldn't finish installing.", 'no room'));
  const thrown = install(Promise.reject(new Error('spawn EACCES')), [undefined]);
  assert.equal(await thrown.run, false);
  assert.deepEqual(thrown.shown.at(-1), failedView("Skalet couldn't finish installing.", 'Error: spawn EACCES'));
});

test("an install Skalet never answers after, or one the shell can't attach to as its owner, says so", async () => {
  const silent = install(Promise.resolve({ kind: 'done' }), ['same']);
  assert.equal(await silent.run, false);
  assert.deepEqual(
    silent.shown.at(-1),
    failedView("Skalet was installed, but it didn't start.", 'It gave no answer within a minute.'),
  );
  assert.ok(silent.clock() > 5000, 'it waited its limit, by the clock it was given');
  const stranger = install(Promise.resolve({ kind: 'done' }), [undefined, 'b'], false);
  assert.equal(await stranger.run, false);
  assert.deepEqual(stranger.shown.at(-1), failedView("Skalet started, but this app couldn't open it as yours."));
});

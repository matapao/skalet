// GET /harnesses: each harness as its runtime's health says, mapped as Zirbel's local harnesses map it, with the model
// tiers every one takes and the efforts each offers; asked of its runtime at most every few seconds.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { RuntimeHealth } from 'celler/harness';
import { statusOf } from '../src/harnesses.ts';
import { AUTH, FakeRuntime, harness, startEngine } from './support.ts';

const TIERS = [
  { value: 'fast', name: 'Fast' },
  { value: 'balanced', name: 'Balanced' },
  { value: 'strong', name: 'Strong' },
];
const efforts = (...values: [string, string][]) => ({
  currentValue: '',
  options: values.map(([value, name]) => ({ value, name })),
});
const CLAUDE_EFFORTS = efforts(
  ['low', 'Low'],
  ['medium', 'Medium'],
  ['high', 'High'],
  ['xhigh', 'Extra high'],
  ['max', 'Max'],
);
const CODEX_EFFORTS = efforts(
  ['minimal', 'Minimal'],
  ['low', 'Low'],
  ['medium', 'Medium'],
  ['high', 'High'],
  ['xhigh', 'Extra high'],
  ['max', 'Max'],
);

test('each harness: whether it is ready or wants a sign-in, its model tiers, and the efforts it offers', async (t) => {
  const signedOut = new FakeRuntime({
    ok: false,
    fix: 'login',
    program: '/opt/homebrew/bin/claude',
    detail: 'Claude Code 2.1.330 · not logged in to Claude',
  });
  const engine = await startEngine(t, [harness('claude-code', signedOut), harness('codex', new FakeRuntime())]);
  const response = await fetch(`${engine.url}/harnesses`, { headers: AUTH });
  assert.equal(response.status, 200);
  assert.match(response.headers.get('content-type') ?? '', /^application\/json/);
  assert.deepEqual(await response.json(), {
    harnesses: [
      {
        id: 'claude-code',
        name: 'Claude Code',
        ready: false,
        signIn: true,
        model: { currentValue: '', options: TIERS },
        effort: CLAUDE_EFFORTS,
      },
      {
        id: 'codex',
        name: 'Codex',
        ready: true,
        signIn: false,
        model: { currentValue: '', options: TIERS },
        effort: CODEX_EFFORTS,
      },
    ],
  });
});

test("a runtime's health, as a harness's status: ready, a sign-in, its own words, or unavailable", () => {
  const health = (more: Partial<RuntimeHealth>): RuntimeHealth => ({ ok: false, checkedAt: 0, detail: '', ...more });
  assert.deepEqual(statusOf(health({ ok: true, detail: 'Claude Code 2.1.330 (not yet test-run)' })), {
    ready: true,
    signIn: false,
  });
  assert.deepEqual(statusOf(health({ fix: 'login', program: '/bin/codex', detail: 'Codex 0.171.0 · not signed in' })), {
    ready: false,
    signIn: true,
  });
  const missing = "Claude Code isn't on this device, or Skalet hasn't found it.";
  assert.deepEqual(statusOf(health({ fix: 'find', detail: missing })), {
    ready: false,
    signIn: false,
    detail: missing,
  });
  // Found, but not one that runs here: its runtime's words, as long as a status takes them.
  const old = `Claude Code 2.0.1 is older than 2.1.330, the oldest that runs here. ${'Update it. '.repeat(40)}`;
  assert.deepEqual(statusOf(health({ program: '/bin/claude', detail: old })), {
    ready: false,
    signIn: false,
    detail: old.slice(0, 300),
  });
  // One that couldn't be checked, or whose check failed, says no more.
  const unavailable = { ready: false, signIn: false, detail: 'Unavailable on this device' };
  assert.deepEqual(
    statusOf(health({ detail: 'Claude Code could not be checked: EACCES /Users/x/.local/bin' })),
    unavailable,
  );
  assert.deepEqual(statusOf(null), unavailable);
});

test('a harness Skalet did not hand over, and one whose check throws, are unavailable; the others stay usable', async (t) => {
  const throwing = new FakeRuntime();
  throwing.health = () => Promise.reject(new Error('The check broke.'));
  const engine = await startEngine(t, [
    { id: 'claude-code', name: 'Claude Code', signIn: 'Sign in.', unavailable: "Skalet didn't hand Claude Code over." },
    harness('codex', throwing),
  ]);
  const { harnesses } = (await (await fetch(`${engine.url}/harnesses`, { headers: AUTH })).json()) as {
    harnesses: { id: string; ready: boolean; signIn: boolean; detail?: string }[];
  };
  assert.deepEqual(
    harnesses.map(({ id, ready, signIn, detail }) => ({ id, ready, signIn, detail })),
    [
      { id: 'claude-code', ready: false, signIn: false, detail: "Skalet didn't hand Claude Code over." },
      { id: 'codex', ready: false, signIn: false, detail: 'Unavailable on this device' },
    ],
  );
});

test("a harness's runtime is asked once for the requests that come together, and again after a failed run", async (t) => {
  const fake = new FakeRuntime({}, (run) => run.finish({ ok: false, error: 'Signed out meanwhile.' }));
  const engine = await startEngine(t, [harness('claude-code', fake)]);
  const list = () => fetch(`${engine.url}/harnesses`, { headers: AUTH }).then((response) => response.json());
  await Promise.all([list(), list(), list()]);
  await list();
  assert.equal(fake.checks, 1);
  const turn = await fetch(`${engine.url}/turns`, {
    method: 'POST',
    headers: { ...AUTH, 'content-type': 'application/json' },
    body: JSON.stringify({ turn: 'turn0001', harness: 'claude-code', prompt: 'Hi' }),
  });
  await turn.text();
  assert.equal(fake.checks, 1, 'the turn took the status the list had');
  await list();
  assert.equal(fake.checks, 2, 'the failed run had the status asked again');
});

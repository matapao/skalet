// What a runtime's card offers of its maker's own installer (runtime-install.ts), from what Skalet says of the runtime
// (internal/runtimes: Status, InstallView).
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { installNote, installStep, type Installable } from './runtime-install.ts';

const claude: Installable = {
  name: 'Claude Code',
  program: null,
  maker: 'Anthropic',
  installable: true,
  installRun: null,
};
const codex: Installable = { name: 'Codex', program: null, maker: 'OpenAI', installable: true, installRun: null };

test("a missing runtime is offered its maker's own installer, by name", () => {
  assert.deepEqual(installStep(claude), {
    kind: 'offer',
    label: 'Install Claude Code',
    note: "Skalet runs Anthropic's own installer, as Anthropic publishes it.",
  });
  assert.deepEqual(installStep(codex), {
    kind: 'offer',
    label: 'Install Codex',
    note: installNote('OpenAI'),
  });
  assert.equal(installNote('OpenAI'), "Skalet runs OpenAI's own installer, as OpenAI publishes it.");
});

test('an install under way shows how it goes, whatever else is known', () => {
  const running = { state: 'running' as const, said: 'Downloading\n40%', error: null };
  assert.deepEqual(installStep({ ...claude, installRun: running }), {
    kind: 'running',
    text: "Installing Claude Code with Anthropic's own installer…",
    said: 'Downloading\n40%',
  });
  assert.equal(installStep({ ...codex, program: '/h/.local/bin/codex', installRun: running }).kind, 'running');
});

test('an install that failed says why, with what the installer said last, and offers to try again', () => {
  const run = {
    state: 'failed' as const,
    said: 'curl: (6) Could not resolve host',
    error: 'curl: (6) Could not resolve host',
  };
  assert.deepEqual(installStep({ ...codex, installRun: run }), {
    kind: 'failed',
    error: 'curl: (6) Could not resolve host',
    said: 'curl: (6) Could not resolve host',
    label: 'Try again',
    note: installNote('OpenAI'),
  });
  const silent = installStep({ ...codex, installRun: { state: 'failed', said: '', error: null } });
  assert.equal(silent.kind === 'failed' && silent.error, "The install didn't finish.");
});

test('a runtime that is there is offered no install; one installed from here says so once', () => {
  assert.deepEqual(installStep({ ...claude, program: '/usr/local/bin/claude' }), { kind: 'none' });
  assert.deepEqual(
    installStep({ ...claude, program: '/h/.local/bin/claude', installRun: { state: 'done', said: 'ok', error: null } }),
    { kind: 'done', text: "Installed with Anthropic's own installer." },
  );
  // A program found again after a failed install: the failure is over, and the card goes on to its sign-in.
  assert.deepEqual(
    installStep({
      ...claude,
      program: '/opt/homebrew/bin/claude',
      installRun: { state: 'failed', said: '', error: 'x' },
    }),
    { kind: 'none' },
  );
});

test("a system its makers publish no installer for is offered none, only the maker's page", () => {
  assert.deepEqual(installStep({ ...claude, installable: false }), { kind: 'none' });
  assert.deepEqual(
    installStep({ ...claude, installable: false, installRun: { state: 'failed', said: '', error: 'x' } }),
    { kind: 'none' },
  );
});

// `pnpm check:mac`: what CI no longer runs on macOS, whose runners cost about ten times Linux's, run on a Mac before a
// push to main or a release tag. The core's suite, whose agents' sandbox settings are macOS's own there, and the desktop
// shell's windows and its packed app, which Playwright drives on this screen (unlocked). `pnpm check` itself runs the Go
// tests here. Every step runs even after one fails, and it ends with what passed and what failed.
import { spawnSync } from 'node:child_process';

if (process.platform !== 'darwin') {
  console.error('pnpm check:mac runs on a Mac only.');
  process.exit(1);
}

/** @type {[what: string, command: string, args: string[]][]} Each step: what it checks, then the command. */
const STEPS = [
  ['the binary the shell runs', 'go', ['build', '-o', 'bin/skalet', './cmd/skalet']],
  ['core: typecheck', 'pnpm', ['--dir', 'core', 'typecheck']],
  ['core: lint', 'pnpm', ['--dir', 'core', 'lint']],
  ['core: tests, with the coverage floors', 'pnpm', ['--dir', 'core', 'test:coverage']],
  ['desktop: Electron', 'pnpm', ['--dir', 'desktop', 'electron:fetch']],
  ['desktop: typecheck', 'pnpm', ['--dir', 'desktop', 'typecheck']],
  ['desktop: lint', 'pnpm', ['--dir', 'desktop', 'lint']],
  ['desktop: tests, with the coverage floors', 'pnpm', ['--dir', 'desktop', 'test:coverage']],
  ['desktop: its windows', 'pnpm', ['--dir', 'desktop', 'test:e2e']],
  ['desktop: the packed app', 'pnpm', ['--dir', 'desktop', 'pack:app']],
  ['desktop: the packed app, run', 'pnpm', ['--dir', 'desktop', 'test:packed']],
];

// pnpm 12 is a program of its own (npm_execpath names it); an earlier pnpm is a script for this Node to run.
const exec = process.env.npm_execpath;
const run = (command, args) => {
  if (command !== 'pnpm') return spawnSync(command, args, { stdio: 'inherit' });
  if (exec && !/\.[cm]?js$/.test(exec)) return spawnSync(exec, args, { stdio: 'inherit' });
  return exec
    ? spawnSync(process.execPath, [exec, ...args], { stdio: 'inherit' })
    : spawnSync('pnpm', args, { stdio: 'inherit' });
};

const results = [];
for (const [what, command, args] of STEPS) {
  console.log(`\n== ${what}`);
  const started = performance.now();
  const { status } = run(command, args);
  results.push({ what, ok: status === 0, seconds: ((performance.now() - started) / 1000).toFixed(1) });
}

console.log('\n== pnpm check:mac');
for (const { what, ok, seconds } of results) console.log(`${ok ? 'pass' : 'FAIL'}  ${what} (${seconds} s)`);
const failed = results.filter(({ ok }) => !ok).map(({ what }) => what);
if (failed.length) {
  console.error(`\nFailed: ${failed.join(', ')}. Fix them and run \`pnpm check:mac\` again.`);
  process.exitCode = 1;
}

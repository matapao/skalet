// `pnpm test:coverage`'s Go half: the Go tests as `pnpm test` runs them (-race -shuffle=on -count=1), measuring every
// package's statements whichever package's tests reach them (-coverpkg), and failing below the floor. The floor is
// what the tests reached when it was set, rounded down: raise it as they reach more, never lower it.
import { execFileSync } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';

const FLOOR = 74; // per cent of statements: 75.1 to 75.2 on macOS when set (2026-11), and CI measures on Linux

const dir = mkdtempSync(path.join(tmpdir(), 'skalet-go-coverage-'));
try {
  const profile = path.join(dir, 'cover.out');
  execFileSync(
    'go',
    ['test', '-race', '-shuffle=on', '-count=1', '-coverpkg=./...', `-coverprofile=${profile}`, './...'],
    {
      stdio: 'inherit',
    },
  );
  const summary = execFileSync('go', ['tool', 'cover', `-func=${profile}`], { encoding: 'utf8' });
  const total = Number(/^total:.*?([\d.]+)%$/m.exec(summary)?.[1]);
  console.log(`Go coverage: ${total}% of statements (floor ${FLOOR}%)`);
  if (!(total >= FLOOR)) {
    console.error(`Go coverage is below its floor of ${FLOOR}%: test what the change added.`);
    process.exitCode = 1;
  }
} finally {
  rmSync(dir, { recursive: true, force: true });
}

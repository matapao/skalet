// `node scripts/test-system.mjs [skalet]`: Skalet set up as its own OS user for real, then taken away again, on the
// computer it runs on: CI's Linux and Windows runners (an administrator already, or sudo without a password), and a
// throwaway Linux container. It changes the system's users and services, so no test suite runs it. It installs with
// the owner's flags the desktop app passes, finds the service by its announced launcher, checks the owner's token and
// its proof, the owner's gate, a restart from its own program, and the program the owner can replace and Skalet's own
// user can't, then uninstalls with --purge and checks that nothing of it is left. Every step says what it checks.
import { spawnSync } from 'node:child_process';
import { createHash, createHmac, randomBytes } from 'node:crypto';
import { existsSync, readFileSync, statSync } from 'node:fs';
import { homedir, userInfo } from 'node:os';
import path from 'node:path';

/** How long the service may take to start, or to start again: a boot's worth on a slow runner. */
const START_MS = 90_000;
/** How long a request to it may take. */
const REQUEST_MS = 5000;

const windows = process.platform === 'win32';
const root = path.resolve(import.meta.dirname, '..');
const skalet = path.resolve(process.argv[2] ?? path.join(root, 'bin', windows ? 'skalet.exe' : 'skalet'));
const person = userInfo().username;
const env = process.env;

const layout = {
  linux: { announced: '/run/skalet/launcher', program: '/usr/local/lib/skalet/skalet', user: 'skalet' },
  darwin: {
    announced: '/Library/Application Support/Skalet/run/launcher',
    program: '/Library/Application Support/Skalet/bin/skalet',
    user: '_skalet',
  },
  win32: {
    announced: path.win32.join(env.ProgramData ?? 'C:\\ProgramData', 'Skalet', 'run', 'launcher'),
    program: path.win32.join(env.ProgramFiles ?? 'C:\\Program Files', 'Skalet', 'skalet.exe'),
    user: 'skalet',
  },
}[process.platform];
if (!layout) throw new Error(`No layout for ${process.platform}`);
const account = {
  linux: path.join(env.XDG_CONFIG_HOME ?? path.join(homedir(), '.config'), 'Skalet'),
  darwin: path.join(homedir(), 'Library', 'Application Support', 'Skalet'),
  win32: path.join(env.LOCALAPPDATA ?? path.join(homedir(), 'AppData', 'Local'), 'Skalet'),
}[process.platform];
const tokenFile = path.join(account ?? '', 'owner-token');

let failed = false;
function check(what, ok, detail = '') {
  console.log(`${ok ? 'pass' : 'FAIL'}  ${what}${detail ? `: ${detail}` : ''}`);
  if (!ok) failed = true;
  return ok;
}

/** skalet system <args>, as an administrator: sudo without a password on Unix, as it is on Windows' runners. */
function system(...args) {
  const run = windows
    ? spawnSync(skalet, ['system', ...args], { encoding: 'utf8' })
    : spawnSync('sudo', ['-n', skalet, 'system', ...args], { encoding: 'utf8' });
  return { ok: run.status === 0, out: `${run.stdout ?? ''}${run.stderr ?? ''}`.trim() };
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const request = (url, init = {}) => fetch(url, { ...init, redirect: 'error', signal: AbortSignal.timeout(REQUEST_MS) });

async function launcher() {
  const end = Date.now() + START_MS;
  while (Date.now() < end) {
    try {
      const record = JSON.parse(readFileSync(layout.announced, 'utf8'));
      const health = await (await request(`${record.launcher}/api/health`)).json();
      if (typeof health.boot === 'string') return { origin: record.launcher, boot: health.boot };
    } catch {
      // not yet
    }
    await sleep(500);
  }
  return undefined;
}

function proofOf(token, nonce, port) {
  const key = createHash('sha256').update(token).digest();
  return createHmac('sha256', key).update(`skalet owner proof\0${nonce}\0${port}`).digest('hex');
}

async function main() {
  check('this skalet exists', existsSync(skalet), skalet);
  const install = system(
    'install',
    '--owner',
    person,
    ...(windows ? ['--owner-local', env.LOCALAPPDATA ?? ''] : []),
    '--keep-log',
  );
  if (!check('skalet system install', install.ok, install.ok ? '' : install.out)) return;
  console.log(install.out.replace(/^/gm, '      '));

  const found = await launcher();
  if (!check('the service announces its launcher and answers its health', found !== undefined)) return;
  const { origin, boot } = found;
  const token = existsSync(tokenFile) ? readFileSync(tokenFile, 'utf8').trim() : '';
  check("the owner's token is in the person's account folder", token.length >= 43, tokenFile);
  const nonce = randomBytes(32).toString('hex');
  const proof = await (await request(`${origin}/api/owner/proof?nonce=${nonce}`)).json();
  check(
    "the service proves it holds the token's hash",
    proof.proof === proofOf(token, nonce, Number(new URL(origin).port)),
  );
  check('the owner gate refuses a request without the token', (await request(`${origin}/api/apps`)).status === 401);
  const owned = await request(`${origin}/api/apps`, { headers: { 'x-skalet-owner': token } });
  check('and lets the owner in', owned.status === 200);

  if (!windows) {
    const mode = statSync(layout.program);
    check("the program is the owner's", mode.uid === userInfo().uid, `uid ${mode.uid}`);
    const write = spawnSync('sudo', ['-n', '-u', layout.user, 'test', '-w', layout.program]);
    check("Skalet's own user can't change its program", write.status !== 0);
  }

  // Its own origin, as the desktop app sends: Node's fetch marks a request as a browser's (Sec-Fetch-Mode), and a
  // state-changing one without an Origin is refused.
  const restart = await request(`${origin}/api/owner/restart`, {
    method: 'POST',
    headers: { 'x-skalet-owner': token, origin },
  });
  check('the owner asks it to restart', restart.status === 202, String(restart.status));
  const end = Date.now() + START_MS;
  let again;
  while (Date.now() < end && (again === undefined || again.boot === boot)) {
    await sleep(500);
    again = await launcher();
  }
  check('it starts again from its own program', again !== undefined && again.boot !== boot);

  const status = system('status');
  check('skalet system status', status.ok, status.ok ? '' : status.out);
  console.log(status.out.replace(/^/gm, '      '));
}

try {
  await main();
} finally {
  const uninstall = system(
    'uninstall',
    '--purge',
    '--owner',
    person,
    ...(windows ? ['--owner-local', env.LOCALAPPDATA ?? ''] : []),
    '--keep-log',
  );
  check('skalet system uninstall --purge', uninstall.ok, uninstall.ok ? '' : uninstall.out);
  check('the launcher is announced no more', !existsSync(layout.announced));
  check("the owner's token is gone", !existsSync(tokenFile));
  const user = windows
    ? spawnSync(path.win32.join(env.SystemRoot ?? 'C:\\Windows', 'System32', 'net.exe'), ['user', layout.user]).status
    : spawnSync('/usr/bin/id', [layout.user]).status;
  check(`the user ${layout.user} is gone`, user !== 0);
  if (!windows) check('the program is gone', !existsSync(layout.program));
  if (process.platform === 'linux') {
    const unit = spawnSync('systemctl', ['cat', 'skalet.service']).status;
    check('the unit is gone', unit !== 0);
  }
  process.exitCode = failed ? 1 : 0;
}

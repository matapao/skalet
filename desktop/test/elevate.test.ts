// Finishing Skalet's install with the system's own prompt (elevate.ts): the command Skalet's own install gets, the
// setup log's reason, macOS's package (its script, its distribution, its welcome, and, on a Mac, macOS's own tools
// making it), Windows' quoting (fast-check, against CommandLineToArgvW's rules and PowerShell's), and how each system's
// run ends, with what it runs and reads stood in for.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { test } from 'node:test';
import fc from 'fast-check';
import {
  distribution,
  elevate,
  packageCommands,
  packageNames,
  packageVersion,
  postinstall,
  powershellCommand,
  powershellScript,
  psQuote,
  requestFor,
  setupFailure,
  setupLogPath,
  shellQuote,
  systemArgs,
  validLogin,
  validProgram,
  welcome,
  windowsArg,
  type ElevateDeps,
  type Ran,
} from '../src/elevate.js';

test("Skalet's own install gets the person, the packed shell's Electron as Node, and keeps its log", () => {
  assert.deepEqual(systemArgs({ action: 'install', owner: 'ada' }), [
    'system',
    'install',
    '--owner',
    'ada',
    '--keep-log',
  ]);
  assert.deepEqual(
    systemArgs({
      action: 'install',
      owner: 'Ada Lovelace',
      ownerLocal: 'C:\\Users\\Ada\\AppData\\Local',
      node: { program: '/Applications/Skalet.app/Contents/MacOS/Skalet', electron: true },
    }),
    [
      'system',
      'install',
      '--owner',
      'Ada Lovelace',
      '--owner-local',
      'C:\\Users\\Ada\\AppData\\Local',
      '--node',
      '/Applications/Skalet.app/Contents/MacOS/Skalet',
      '--node-electron',
      '--keep-log',
    ],
  );
  assert.deepEqual(
    systemArgs({ action: 'uninstall', owner: 'ada', purge: true, node: { program: '/x', electron: false } }),
    ['system', 'uninstall', '--purge', '--owner', 'ada', '--keep-log'],
    'uninstall takes --purge, and no Node',
  );
  assert.deepEqual(
    systemArgs({ action: 'install', owner: 'ada', purge: true, node: { program: '/n', electron: false } }),
    ['system', 'install', '--owner', 'ada', '--node', '/n', '--keep-log'],
  );
});

test("the request is the person's: their login, their LOCALAPPDATA on Windows, and Node only from a packed shell", () => {
  const mac = { platform: 'darwin' as const, username: 'ada', home: '/Users/ada', env: {} };
  assert.deepEqual(requestFor('install', mac), { action: 'install', owner: 'ada' }, "a checkout's Node is in the home");
  assert.deepEqual(requestFor('install', { ...mac, packed: '/Applications/Skalet.app/Contents/MacOS/Skalet' }), {
    action: 'install',
    owner: 'ada',
    node: { program: '/Applications/Skalet.app/Contents/MacOS/Skalet', electron: true },
  });
  assert.deepEqual(requestFor('uninstall', { ...mac, packed: '/x' }), { action: 'uninstall', owner: 'ada' });
  const windows = { platform: 'win32' as const, username: 'Ada', home: 'C:\\Users\\Ada\\' };
  assert.deepEqual(requestFor('install', { ...windows, env: { LOCALAPPDATA: 'D:\\Local' } }), {
    action: 'install',
    owner: 'Ada',
    ownerLocal: 'D:\\Local',
  });
  assert.equal(requestFor('install', { ...windows, env: {} }).ownerLocal, 'C:\\Users\\Ada\\AppData\\Local');
});

test("the setup log is where each system keeps Skalet's folders, and its last failed: line is the reason", () => {
  assert.equal(setupLogPath('darwin', {}), '/Library/Application Support/Skalet/setup.log');
  assert.equal(setupLogPath('linux', {}), '/var/log/skalet-setup.log');
  assert.equal(setupLogPath('win32', { ProgramData: 'D:\\Data\\' }), 'D:\\Data\\Skalet\\setup.log');
  assert.equal(setupLogPath('win32', { ProgramData: 'relative' }), 'C:\\ProgramData\\Skalet\\setup.log');
  assert.equal(
    setupFailure('  1. Make the folder\nfailed: step 3 (Make the user) failed: no\n\n'),
    'step 3 (Make the user) failed: no',
  );
  assert.equal(setupFailure('  1. Make the folder\r\nfailed: refused\r\n'), 'refused');
  assert.equal(setupFailure('failed: once\n  2. then went on\n'), undefined, 'only the last line says how it ended');
  assert.equal(setupFailure(''), undefined);
  assert.equal(setupFailure('failed:   \n'), undefined, 'a failed: line with no reason says none');
  assert.equal(setupFailure('failed: ' + 'x'.repeat(2000))?.length, 600);
});

test('a package script names only a login and a program it can say as they are', () => {
  for (const name of ['ada', 'ada.lovelace', 'a_b-c', 'A1']) assert.ok(validLogin(name), name);
  for (const name of ['', '-rf', 'ada lovelace', "ada'", 'ada\n', 'a'.repeat(65), 'åse'])
    assert.ok(!validLogin(name), JSON.stringify(name));
  assert.ok(validProgram('/Applications/Skalet.app/Contents/Resources/skalet/skalet', 'darwin'));
  assert.ok(validProgram('C:\\Program Files\\Skalet\\skalet.exe', 'win32'));
  assert.ok(!validProgram('bin/skalet', 'linux'));
  assert.ok(!validProgram('/a\nb', 'linux'));
  assert.ok(!validProgram('/a\0b', 'darwin'));
  assert.ok(!validProgram('/unix/path', 'win32'));
});

/** A POSIX shell's reading of words in single quotes, with \' between them, as postinstall writes them. */
function shellWord(quoted: string): string {
  let out = '';
  let i = 0;
  while (i < quoted.length) {
    if (quoted.startsWith("\\'", i)) {
      out += "'";
      i += 2;
      continue;
    }
    assert.equal(quoted[i], "'", 'a word is quotes, or an escaped quote');
    const end = quoted.indexOf("'", i + 1);
    assert.ok(end > i);
    out += quoted.slice(i + 1, end);
    i = end + 1;
  }
  return out;
}

test('a word in the script reads back as it is (fast-check), and as /bin/sh reads it', () => {
  fc.assert(fc.property(fc.string({ unit: 'binary' }), (word) => shellWord(shellQuote(word)) === word));
  if (process.platform === 'win32') return;
  for (const word of ["it's", "'", "''", '$HOME `id` "x" \\n', '', 'a b']) {
    const ran = spawnSync('/bin/sh', ['-c', `printf %s ${shellQuote(word)}`], { encoding: 'utf8' });
    assert.equal(ran.stdout, word);
  }
});

test("the package's script runs Skalet's own command, and nothing else", () => {
  assert.equal(
    postinstall("/Applications/Ada's Apps/Skalet.app/Contents/Resources/skalet/skalet", [
      'system',
      'install',
      '--owner',
      'ada',
      '--keep-log',
    ]),
    [
      '#!/bin/sh',
      "# Skalet's installer: macOS's Installer runs this, as root, and Skalet's own command does the rest.",
      "exec '/Applications/Ada'\\''s Apps/Skalet.app/Contents/Resources/skalet/skalet' 'system' 'install' '--owner' 'ada' '--keep-log'",
      '',
    ].join('\n'),
  );
});

test("the package reads as installing Skalet, or uninstalling it, in Installer's own words", () => {
  assert.deepEqual(packageNames('install'), { identifier: 'app.skalet.install', title: 'Skalet' });
  assert.deepEqual(packageNames('uninstall'), { identifier: 'app.skalet.uninstall', title: 'Skalet Uninstaller' });
  assert.equal(packageVersion('0.1.0'), '0.1.0');
  assert.equal(packageVersion('1.2.3-dev'), '1.2.3');
  assert.equal(packageVersion('dev'), '0');
  const made = distribution('install', '0.1.0');
  assert.match(made, /<title>Skalet<\/title>/);
  assert.match(made, /<welcome file="welcome.html" mime-type="text\/html"\/>/);
  assert.match(made, /customize="never"/);
  // This Mac's own disk only, and no question of where or for whom: Installer's "for all users" pane never shows.
  assert.match(made, /rootVolumeOnly="true"/);
  assert.doesNotMatch(made, /<domains/);
  assert.match(made, /<pkg-ref id="app.skalet.install" version="0.1.0" onConclusion="none">component.pkg<\/pkg-ref>/);
  assert.match(distribution('uninstall', 'x'), /<title>Skalet Uninstaller<\/title>[\s\S]*version="0"/);
  const words = (html: string) => html.replaceAll(/<[^>]+>/g, ' ').replaceAll(/\s+/g, ' ');
  assert.match(words(welcome({ action: 'install', owner: 'ada' })), /This installs Skalet on this Mac\./);
  assert.match(words(welcome({ action: 'install', owner: 'ada' })), /asks for your password once/);
  assert.match(words(welcome({ action: 'uninstall', owner: 'ada' })), /data and sign-ins stay/);
  assert.match(words(welcome({ action: 'uninstall', owner: 'ada', purge: true })), /are deleted too/);
  for (const html of [welcome({ action: 'install', owner: 'a' }), welcome({ action: 'uninstall', owner: 'a' })])
    assert.doesNotMatch(words(html), /\b(user|service|daemon|account|terminal|sudo|administrator)\b/i);
  assert.deepEqual(packageCommands('/tmp/f', 'install', '0.1.0'), [
    [
      '/usr/bin/pkgbuild',
      [
        '--nopayload',
        '--scripts',
        '/tmp/f/scripts',
        '--identifier',
        'app.skalet.install',
        '--version',
        '0.1.0',
        '/tmp/f/component.pkg',
      ],
    ],
    [
      '/usr/bin/productbuild',
      [
        '--distribution',
        '/tmp/f/distribution.xml',
        '--resources',
        '/tmp/f/resources',
        '--package-path',
        '/tmp/f',
        '/tmp/f/Skalet.pkg',
      ],
    ],
  ]);
});

test(
  "on a Mac, macOS's own pkgbuild and productbuild make the package, its script and title as written",
  {
    skip: process.platform !== 'darwin',
  },
  () => {
    const folder = mkdtempSync(path.join(tmpdir(), 'skalet-package-'));
    try {
      const script = postinstall('/opt/skalet', ['system', 'install', '--owner', 'ada', '--keep-log']);
      mkdirSync(path.join(folder, 'scripts'));
      mkdirSync(path.join(folder, 'resources'));
      writeFileSync(path.join(folder, 'scripts', 'postinstall'), script, { mode: 0o755 });
      writeFileSync(path.join(folder, 'distribution.xml'), distribution('install', '0.1.0'));
      writeFileSync(path.join(folder, 'resources', 'welcome.html'), welcome({ action: 'install', owner: 'ada' }));
      for (const [file, args] of packageCommands(folder, 'install', '0.1.0')) {
        const ran = spawnSync(file, args, { encoding: 'utf8' });
        assert.equal(ran.status, 0, ran.stderr);
      }
      const expanded = path.join(folder, 'expanded');
      const ran = spawnSync('/usr/sbin/pkgutil', ['--expand-full', path.join(folder, 'Skalet.pkg'), expanded], {
        encoding: 'utf8',
      });
      assert.equal(ran.status, 0, ran.stderr);
      assert.match(readFileSync(path.join(expanded, 'Distribution'), 'utf8'), /<title>Skalet<\/title>/);
      assert.equal(readFileSync(path.join(expanded, 'component.pkg', 'Scripts', 'postinstall'), 'utf8'), script);
    } finally {
      rmSync(folder, { recursive: true, force: true });
    }
  },
);

/** CommandLineToArgvW's reading of a command line's arguments (2008 and later), for the arguments after the program. */
function argv(line: string): string[] {
  const args: string[] = [];
  let i = 0;
  while (i < line.length) {
    while (line[i] === ' ' || line[i] === '\t') i++;
    if (i >= line.length) break;
    let arg = '';
    let quoted = false;
    for (; i < line.length; i++) {
      const c = line[i];
      if (!quoted && (c === ' ' || c === '\t')) break;
      if (c === '\\') {
        let slashes = 0;
        while (line[i] === '\\') {
          slashes++;
          i++;
        }
        if (line[i] === '"') {
          arg += '\\'.repeat(Math.floor(slashes / 2));
          if (slashes % 2 === 1) arg += '"';
          else quoted = !quoted;
        } else {
          arg += '\\'.repeat(slashes);
          i--;
        }
        continue;
      }
      if (c === '"') {
        if (quoted && line[i + 1] === '"') {
          arg += '"';
          i++;
        } else quoted = !quoted;
        continue;
      }
      arg += c;
    }
    args.push(arg);
  }
  return args;
}

test("a Windows argument reads back as it is, by CommandLineToArgvW's rules (fast-check)", () => {
  const word = fc.string({ unit: fc.constantFrom('a', ' ', '\t', '"', '\\', 'å', ':', "'") });
  fc.assert(
    fc.property(fc.array(word, { minLength: 1, maxLength: 5 }), (args) => {
      assert.deepEqual(argv(args.map(windowsArg).join(' ')), args);
    }),
  );
  assert.equal(windowsArg('plain'), 'plain');
  assert.equal(windowsArg(''), '""');
  assert.equal(windowsArg('C:\\Program Files\\'), '"C:\\Program Files\\\\"');
});

test('a PowerShell string reads back as it is: each of its single quotes doubled (fast-check)', () => {
  const read = (quoted: string) => quoted.slice(1, -1).replaceAll(/(['\u2018\u2019\u201a\u201b])\1/g, '$1');
  fc.assert(
    fc.property(
      fc.string({ unit: fc.constantFrom('a', "'", '\u2018', '\u2019', '\u201a', '\u201b', ' ', '$') }),
      (text) => {
        const quoted = psQuote(text);
        assert.ok(quoted.startsWith("'") && quoted.endsWith("'"));
        assert.equal(read(quoted), text);
      },
    ),
  );
});

test("UAC's prompt raises Skalet's own command through PowerShell, given whole, and exits with its code", () => {
  const script = powershellScript("C:\\Ada's\\skalet.exe", ['system', 'install', '--owner', 'Ada L', '--keep-log']);
  assert.match(
    script,
    /Start-Process -FilePath 'C:\\Ada''s\\skalet\.exe' -ArgumentList 'system install --owner "Ada L" --keep-log' -Verb RunAs -WindowStyle Hidden -Wait -PassThru/,
  );
  assert.match(script, /exit \$p\.ExitCode/);
  assert.match(script, /NativeErrorCode -eq 1223\) \{ exit 1223 \}/);
  const [program, args] = powershellCommand({ SystemRoot: 'D:\\Windows\\' }, script);
  assert.equal(program, 'D:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe');
  assert.deepEqual(args.slice(0, 5), [
    '-NoProfile',
    '-NonInteractive',
    '-ExecutionPolicy',
    'Bypass',
    '-EncodedCommand',
  ]);
  assert.equal(Buffer.from(args[5] ?? '', 'base64').toString('utf16le'), script);
  assert.equal(powershellCommand({}, 'x')[0], 'C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe');
});

/** The runner's ways, stood in for: what it runs (answered by answer), the log (by log), and what it writes. */
function stand(
  platform: NodeJS.Platform,
  answer: (file: string, args: readonly string[]) => Ran,
  log?: { text: string; changed: number },
) {
  const ran: [string, readonly string[]][] = [];
  const written: [string, number][] = [];
  const removed: string[] = [];
  const deps: ElevateDeps = {
    platform,
    env: {},
    binary: platform === 'win32' ? 'C:\\Skalet\\skalet.exe' : '/opt/skalet',
    version: '0.1.0',
    run: async (file, args) => {
      ran.push([file, args]);
      return answer(file, args);
    },
    readLog: async () => log,
    makeFolder: async () => '/tmp/made',
    writeFile: async (file, _text, mode) => {
      written.push([file, mode]);
    },
    remove: async (folder) => {
      removed.push(folder);
    },
    now: () => 10_000,
  };
  return { deps, ran, written, removed };
}

const ok: Ran = { code: 0, stdout: '', stderr: '' };
const request = { action: 'install' as const, owner: 'ada' };

test('on macOS the package is made, shown by Installer, and its log says how it went; the folder goes after', async () => {
  const done = stand('darwin', () => ok, { text: '  1. Make the folder\n', changed: 10_500 });
  assert.deepEqual(await elevate(done.deps, request), { kind: 'done' });
  assert.deepEqual(
    done.ran.map(([file]) => file),
    ['/usr/bin/pkgbuild', '/usr/bin/productbuild', '/usr/bin/open'],
  );
  assert.deepEqual(done.ran[2]?.[1], ['-W', '/tmp/made/Skalet.pkg']);
  assert.deepEqual(done.written, [
    ['/tmp/made/scripts/postinstall', 0o755],
    ['/tmp/made/distribution.xml', 0o644],
    ['/tmp/made/resources/welcome.html', 0o644],
  ]);
  assert.deepEqual(done.removed, ['/tmp/made']);
  const failedRun = stand('darwin', () => ok, { text: 'failed: macOS said no\n', changed: 10_000 });
  assert.deepEqual(await elevate(failedRun.deps, request), {
    kind: 'failed',
    reason: "Skalet couldn't finish installing.",
    detail: 'macOS said no',
  });
  const closed = { kind: 'cancelled', reason: 'The installer was closed before it finished.' };
  assert.deepEqual(await elevate(stand('darwin', () => ok).deps, request), closed, 'no log: it never ran');
  assert.deepEqual(
    await elevate(stand('darwin', () => ok, { text: 'failed: old\n', changed: 8000 }).deps, request),
    closed,
    "an earlier run's log says nothing of this one",
  );
  const unmade = stand('darwin', (file) =>
    file.endsWith('pkgbuild') ? { code: 1, stdout: '', stderr: 'no room\n' } : ok,
  );
  assert.deepEqual(await elevate(unmade.deps, request), {
    kind: 'failed',
    reason: "Skalet couldn't finish installing.",
    detail: "macOS couldn't make the installer: no room",
  });
  assert.deepEqual(unmade.removed, ['/tmp/made']);
  const odd = stand('darwin', () => ok);
  assert.equal((await elevate(odd.deps, { action: 'install', owner: 'ada lovelace' })).kind, 'failed');
  assert.deepEqual(odd.ran, [], 'a login no script may name runs nothing');
});

test("on Windows, UAC: done, cancelled (1223), or failed with the log's reason or what PowerShell said", async () => {
  const done = stand('win32', () => ok);
  assert.deepEqual(await elevate(done.deps, request), { kind: 'done' });
  assert.match(done.ran[0]?.[0] ?? '', /powershell\.exe$/);
  assert.deepEqual(await elevate(stand('win32', () => ({ ...ok, code: 1223 })).deps, request), {
    kind: 'cancelled',
    reason: 'You cancelled the password prompt.',
  });
  const logged = stand('win32', () => ({ ...ok, code: 1 }), {
    text: 'failed: the folder was taken\n',
    changed: 10_000,
  });
  assert.deepEqual(await elevate(logged.deps, { ...request, action: 'uninstall' }), {
    kind: 'failed',
    reason: "Skalet couldn't finish uninstalling.",
    detail: 'the folder was taken',
  });
  const said = stand('win32', () => ({ code: 1, stdout: '', stderr: 'Start-Process: not found\n' }));
  assert.deepEqual(await elevate(said.deps, request), {
    kind: 'failed',
    reason: "Skalet couldn't finish installing.",
    detail: 'Start-Process: not found',
  });
  assert.deepEqual(await elevate(stand('win32', () => ({ ...ok, code: 5 })).deps, request), {
    kind: 'failed',
    reason: "Skalet couldn't finish installing.",
    detail: 'exit code 5',
  });
  const zeroButLogged = stand('win32', () => ok, { text: 'failed: half way\n', changed: 10_000 });
  assert.deepEqual(await elevate(zeroButLogged.deps, request), {
    kind: 'failed',
    reason: "Skalet couldn't finish installing.",
    detail: 'half way',
  });
});

test("on Linux, pkexec: done, dismissed (126), refused (127), or failed with Skalet's own reason", async () => {
  const done = stand('linux', () => ok);
  assert.deepEqual(await elevate(done.deps, request), { kind: 'done' });
  assert.deepEqual(done.ran, [
    ['/usr/bin/pkexec', ['/opt/skalet', 'system', 'install', '--owner', 'ada', '--keep-log']],
  ]);
  assert.deepEqual(await elevate(stand('linux', () => ({ ...ok, code: 126 })).deps, request), {
    kind: 'cancelled',
    reason: 'You cancelled the password prompt.',
  });
  assert.deepEqual(await elevate(stand('linux', () => ({ ...ok, code: 127 })).deps, request), {
    kind: 'cancelled',
    reason: "Your password wasn't accepted, so nothing changed.",
  });
  const out = stand('linux', () => ({ code: 1, stdout: '  1. Make it\nfailed: no systemd\n', stderr: '' }));
  assert.deepEqual(await elevate(out.deps, request), {
    kind: 'failed',
    reason: "Skalet couldn't finish installing.",
    detail: 'no systemd',
  });
  const err = stand('linux', () => ({ code: 1, stdout: '', stderr: "skalet: who runs it isn't known\n" }));
  assert.deepEqual(await elevate(err.deps, request), {
    kind: 'failed',
    reason: "Skalet couldn't finish installing.",
    detail: "who runs it isn't known",
  });
  const logged = stand('linux', () => ({ ...ok, code: 1 }), { text: 'failed: from the log\n', changed: 10_000 });
  assert.deepEqual(await elevate(logged.deps, request), {
    kind: 'failed',
    reason: "Skalet couldn't finish installing.",
    detail: 'from the log',
  });
  assert.deepEqual(await elevate(stand('linux', () => ({ ...ok, code: 3 })).deps, request), {
    kind: 'failed',
    reason: "Skalet couldn't finish installing.",
    detail: 'exit code 3',
  });
});

test('a program no prompt may be handed is refused before anything runs', async () => {
  const relative = stand('linux', () => ok);
  relative.deps.binary = 'bin/skalet';
  assert.equal((await elevate(relative.deps, request)).kind, 'failed');
  assert.deepEqual(relative.ran, []);
});

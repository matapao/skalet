// Finishing Skalet's install, or uninstalling it, with the one prompt each system has for it, and never a command for
// the person to type: Skalet's own `skalet system install` (or `uninstall`) runs with the rights the prompt gives, for
// the person who asked (--owner), and leaves what it did in its setup log (--keep-log), whose `failed:` line says why
// it stopped. On macOS, Installer: a package made here and now with macOS's own pkgbuild and productbuild, whose
// script Installer runs, as macOS lets it change its users (a script the password dialog raises may make a user but
// neither change nor delete one). On Windows, the UAC prompt, through PowerShell's Start-Process -Verb RunAs. On Linux,
// polkit's, through pkexec. The builders are pure, and the runner takes what it runs and reads, so its tests run on
// plain Node, on any system. No Electron import.
import { Buffer } from 'node:buffer';

export type Action = 'install' | 'uninstall';

/** What to run with the prompt's rights: install or uninstall, for whom, and, for uninstall, with the data too. */
export type Request = {
  action: Action;
  /** The person's login name, whose account folder gets the owner's token (or loses it). */
  owner: string;
  /** Windows: the person's LOCALAPPDATA, which holds their account folder. */
  ownerLocal?: string;
  /** Uninstall: Skalet's folders too, with the apps' data and sign-ins. */
  purge?: boolean;
  /** Install: the program Skalet runs Node apps on, as Node (--node, --node-electron): the packed app's own Electron,
   *  which everyone here may read. Skalet's own user can't reach the person's home, so never one in it: from a
   *  checkout, none, and Skalet finds Node on its own PATH or runs no Node app. */
  node?: { program: string; electron: boolean };
};

/** How the prompt's run ended: done, cancelled by the person (with what to say), or failed (with why). */
export type Outcome =
  { kind: 'done' } | { kind: 'cancelled'; reason: string } | { kind: 'failed'; reason: string; detail: string };

/** Where the request comes from: this system, the person, the shell's environment and whether it is packed. */
export type Asking = {
  platform: NodeJS.Platform;
  username: string;
  home: string;
  env: Readonly<Record<string, string | undefined>>;
  /** The shell's own program, Electron, when it is packed: Skalet's Node then. */
  packed?: string;
};

/** A request for the person who asks: their login, their LOCALAPPDATA on Windows, and the packed shell's Electron as
 *  Skalet's Node (a checkout's is in the person's home, which Skalet's own user can't reach). */
export function requestFor(action: Action, asking: Asking): Request {
  const request: Request = { action, owner: asking.username };
  if (asking.platform === 'win32')
    request.ownerLocal = asking.env.LOCALAPPDATA || `${asking.home.replace(/\\+$/, '')}\\AppData\\Local`;
  if (action === 'install' && asking.packed) request.node = { program: asking.packed, electron: true };
  return request;
}

/** `skalet system` and its arguments for a request. */
export function systemArgs(request: Request): string[] {
  const args = ['system', request.action];
  if (request.action === 'uninstall' && request.purge) args.push('--purge');
  args.push('--owner', request.owner);
  if (request.ownerLocal !== undefined) args.push('--owner-local', request.ownerLocal);
  if (request.action === 'install' && request.node) {
    args.push('--node', request.node.program);
    if (request.node.electron) args.push('--node-electron');
  }
  args.push('--keep-log');
  return args;
}

/** Where `skalet system … --keep-log` leaves its lines on each system, for anyone here to read. */
export function setupLogPath(platform: NodeJS.Platform, env: Readonly<Record<string, string | undefined>>): string {
  if (platform === 'darwin') return '/Library/Application Support/Skalet/setup.log';
  if (platform === 'win32') {
    const data = env.ProgramData?.includes(':\\') ? env.ProgramData.replace(/\\+$/, '') : 'C:\\ProgramData';
    return `${data}\\Skalet\\setup.log`;
  }
  return '/var/log/skalet-setup.log';
}

/** The longest reason kept from a setup log's `failed:` line. */
const REASON_CHARS = 600;

/** Why a run stopped, from its setup log's last `failed:` line; undefined when it says none. */
export function setupFailure(log: string): string | undefined {
  const lines = log.split(/\r?\n/).filter((line) => line.trim() !== '');
  const last = lines.at(-1);
  if (last === undefined || !last.startsWith('failed:')) return undefined;
  return last.slice('failed:'.length).trim().slice(0, REASON_CHARS) || undefined;
}

/** What the person reads when a run failed: one plain sentence, and the log's own reason as its detail. */
function failed(action: Action, detail: string): Outcome {
  const reason = action === 'install' ? "Skalet couldn't finish installing." : "Skalet couldn't finish uninstalling.";
  return { kind: 'failed', reason, detail };
}

// ---------------------------------------------------------------------------------------------------------- macOS

/** A login name a package's script may name: a macOS short name, as the system makes them. */
export function validLogin(name: string): boolean {
  return /^[A-Za-z0-9._-]{1,64}$/.test(name) && !name.startsWith('-');
}

/** A program's path a script may name: absolute, and no line breaks or NUL in it. */
export function validProgram(file: string, platform: NodeJS.Platform): boolean {
  if (/[\0\r\n]/.test(file)) return false;
  return platform === 'win32' ? /^[A-Za-z]:\\/.test(file) : file.startsWith('/');
}

/** A word for a POSIX shell, as it is: in single quotes, each single quote closed, escaped and opened again. */
export function shellQuote(word: string): string {
  return `'${word.replaceAll("'", `'\\''`)}'`;
}

/** The package's postinstall script: Skalet's own command, with Installer's rights, for the person. */
export function postinstall(binary: string, args: readonly string[]): string {
  return [
    '#!/bin/sh',
    "# Skalet's installer: macOS's Installer runs this, as root, and Skalet's own command does the rest.",
    `exec ${[binary, ...args].map(shellQuote).join(' ')}`,
    '',
  ].join('\n');
}

/** Text for XML, as it is. */
function xml(text: string): string {
  // nosemgrep: javascript.audit.detect-replaceall-sanitization.detect-replaceall-sanitization -- XML's five escapes in full, & first, for Skalet's own title and version in the installer package's distribution
  return text
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&apos;');
}

/** The package's identifier, and its title in Installer's window ("Install <title>"). */
export function packageNames(action: Action): { identifier: string; title: string } {
  return action === 'install'
    ? { identifier: 'app.skalet.install', title: 'Skalet' }
    : { identifier: 'app.skalet.uninstall', title: 'Skalet Uninstaller' };
}

/** The package's version: the binary's own, as a package version reads it, else 0. */
export function packageVersion(version: string): string {
  return /^\d+(\.\d+){0,3}$/.test(version) ? version : (/^\d+(\.\d+){0,3}/.exec(version)?.[0] ?? '0');
}

/** The distribution productbuild wraps the component in: its title and welcome, no choices, this Mac's own disk. */
export function distribution(action: Action, version: string): string {
  const { identifier, title } = packageNames(action);
  return `<?xml version="1.0" encoding="utf-8"?>
<installer-gui-script minSpecVersion="2">
  <title>${xml(title)}</title>
  <welcome file="welcome.html" mime-type="text/html"/>
  <options customize="never" require-scripts="false" rootVolumeOnly="true" hostArchitectures="arm64,x86_64"/>
  <choices-outline>
    <line choice="${identifier}"/>
  </choices-outline>
  <choice id="${identifier}" visible="false" title="${xml(title)}">
    <pkg-ref id="${identifier}"/>
  </choice>
  <pkg-ref id="${identifier}" version="${xml(packageVersion(version))}" onConclusion="none">component.pkg</pkg-ref>
</installer-gui-script>
`;
}

/** The package's welcome page, in the words the person reads in the app. */
export function welcome(request: Request): string {
  const text =
    request.action === 'install'
      ? [
          'This installs Skalet on this Mac.',
          'Skalet gives your apps a place of their own here, away from your files. Installing asks for your password once.',
        ]
      : [
          'This uninstalls Skalet from this Mac: it stops Skalet, and removes the place it gave your apps.',
          request.purge
            ? "Your apps' data and sign-ins are deleted too."
            : "Your apps' data and sign-ins stay, in case you install Skalet again.",
          'Afterwards, you can move the app to the Trash.',
        ];
  return `<!doctype html>
<html><head><meta charset="utf-8"></head>
<body style="font-family: -apple-system, sans-serif; font-size: 13px; line-height: 1.5">
${text.map((line) => `<p>${xml(line)}</p>`).join('\n')}
</body></html>
`;
}

/** The two commands that make the package in folder: the component with its script, then Installer's package. */
export function packageCommands(folder: string, action: Action, version: string): [string, string[]][] {
  const { identifier } = packageNames(action);
  return [
    [
      '/usr/bin/pkgbuild',
      [
        '--nopayload',
        '--scripts',
        `${folder}/scripts`,
        '--identifier',
        identifier,
        '--version',
        packageVersion(version),
        `${folder}/component.pkg`,
      ],
    ],
    [
      '/usr/bin/productbuild',
      [
        '--distribution',
        `${folder}/distribution.xml`,
        '--resources',
        `${folder}/resources`,
        '--package-path',
        folder,
        `${folder}/Skalet.pkg`,
      ],
    ],
  ];
}

// -------------------------------------------------------------------------------------------------------- Windows

/** One argument on a Windows command line, as CommandLineToArgvW reads it back. */
export function windowsArg(arg: string): string {
  if (arg !== '' && !/[\s"]/.test(arg)) return arg;
  let out = '"';
  let slashes = 0;
  for (const char of arg) {
    if (char === '\\') {
      slashes++;
      continue;
    }
    // Backslashes before a quote are doubled, and the quote escaped; elsewhere they stand as they are.
    out += char === '"' ? '\\'.repeat(slashes * 2 + 1) + '"' : '\\'.repeat(slashes) + char;
    slashes = 0;
  }
  return out + '\\'.repeat(slashes * 2) + '"';
}

/** A string for PowerShell, as it is: in single quotes, each of PowerShell's single quotes doubled. */
export function psQuote(text: string): string {
  return `'${text.replaceAll(/['\u2018\u2019\u201a\u201b]/g, (quote) => quote + quote)}'`;
}

/** ERROR_CANCELLED: the person said no to UAC's prompt. */
const WINDOWS_CANCELLED = 1223;

/** The PowerShell that raises skalet with UAC's prompt, waits for it, and exits with its code (1223 if refused). */
export function powershellScript(exe: string, args: readonly string[]): string {
  return [
    "$ErrorActionPreference = 'Stop'",
    'try {',
    `  $p = Start-Process -FilePath ${psQuote(exe)} -ArgumentList ${psQuote(args.map(windowsArg).join(' '))} ` +
      '-Verb RunAs -WindowStyle Hidden -Wait -PassThru',
    '  exit $p.ExitCode',
    '} catch {',
    '  $e = $_.Exception',
    '  while ($e) {',
    `    if ($e -is [System.ComponentModel.Win32Exception] -and $e.NativeErrorCode -eq ${WINDOWS_CANCELLED}) ` +
      `{ exit ${WINDOWS_CANCELLED} }`,
    '    $e = $e.InnerException',
    '  }',
    '  exit 1',
    '}',
    '',
  ].join('\n');
}

/** PowerShell and its arguments for a script, given whole as -EncodedCommand (UTF-16LE, base64): nothing to quote. */
export function powershellCommand(
  env: Readonly<Record<string, string | undefined>>,
  script: string,
): [string, string[]] {
  const root = env.SystemRoot?.includes(':\\') ? env.SystemRoot.replace(/\\+$/, '') : 'C:\\Windows';
  const encoded = Buffer.from(script, 'utf16le').toString('base64');
  return [
    `${root}\\System32\\WindowsPowerShell\\v1.0\\powershell.exe`,
    ['-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-EncodedCommand', encoded],
  ];
}

// ---------------------------------------------------------------------------------------------------------- Linux

/** pkexec's own exit codes: its prompt dismissed, and the person not allowed (a wrong password, or no right). */
const PKEXEC_DISMISSED = 126;
const PKEXEC_REFUSED = 127;

const PKEXEC = '/usr/bin/pkexec';

// ---------------------------------------------------------------------------------------------------------- Runner

export type Ran = { code: number | null; stdout: string; stderr: string };

/** What the runner takes: the system, the binary and its version, and the ways it runs, reads and writes. */
export type ElevateDeps = {
  platform: NodeJS.Platform;
  env: Readonly<Record<string, string | undefined>>;
  binary: string;
  version: string;
  /** Runs a program with its arguments, never through a shell, and gives back how it ended. */
  run: (file: string, args: readonly string[]) => Promise<Ran>;
  /** The setup log's text and when it last changed, if it is there. */
  readLog: (file: string) => Promise<{ text: string; changed: number } | undefined>;
  /** A new private folder for the package, which remove() takes away. */
  makeFolder: () => Promise<string>;
  writeFile: (file: string, text: string, mode: number) => Promise<void>;
  remove: (folder: string) => Promise<void>;
  now: () => number;
};

/** The setup log's reason, if this run (since started) left one; done if it left its lines and no failure. */
async function fromLog(deps: ElevateDeps, request: Request, started: number): Promise<Outcome | undefined> {
  const log = await deps.readLog(setupLogPath(deps.platform, deps.env));
  // A second's slack: a file system may keep a time coarser than the clock's.
  if (!log || log.changed < started - 1000) return undefined;
  const why = setupFailure(log.text);
  return why === undefined ? { kind: 'done' } : failed(request.action, why);
}

async function onMac(deps: ElevateDeps, request: Request, args: string[], started: number): Promise<Outcome> {
  if (!validLogin(request.owner)) return failed(request.action, `${request.owner} isn't a login name Skalet knows.`);
  const folder = await deps.makeFolder();
  try {
    await deps.writeFile(`${folder}/scripts/postinstall`, postinstall(deps.binary, args), 0o755);
    await deps.writeFile(`${folder}/distribution.xml`, distribution(request.action, deps.version), 0o644);
    await deps.writeFile(`${folder}/resources/welcome.html`, welcome(request), 0o644);
    for (const [file, made] of packageCommands(folder, request.action, deps.version)) {
      const ran = await deps.run(file, made);
      if (ran.code !== 0) return failed(request.action, `macOS couldn't make the installer: ${lastLine(ran)}`);
    }
    // Installer shows the package; open -W returns once its window is closed.
    await deps.run('/usr/bin/open', ['-W', `${folder}/Skalet.pkg`]);
    return (
      (await fromLog(deps, request, started)) ?? {
        kind: 'cancelled',
        reason: 'The installer was closed before it finished.',
      }
    );
  } finally {
    await deps.remove(folder);
  }
}

async function onWindows(deps: ElevateDeps, request: Request, args: string[], started: number): Promise<Outcome> {
  const [file, made] = powershellCommand(deps.env, powershellScript(deps.binary, args));
  const ran = await deps.run(file, made);
  if (ran.code === WINDOWS_CANCELLED) return { kind: 'cancelled', reason: 'You cancelled the password prompt.' };
  const logged = await fromLog(deps, request, started);
  if (ran.code === 0) return logged?.kind === 'failed' ? logged : { kind: 'done' };
  return logged?.kind === 'failed' ? logged : failed(request.action, lastLine(ran) || `exit code ${String(ran.code)}`);
}

async function onLinux(deps: ElevateDeps, request: Request, args: string[], started: number): Promise<Outcome> {
  const ran = await deps.run(PKEXEC, [deps.binary, ...args]);
  if (ran.code === 0) return { kind: 'done' };
  if (ran.code === PKEXEC_DISMISSED) return { kind: 'cancelled', reason: 'You cancelled the password prompt.' };
  if (ran.code === PKEXEC_REFUSED)
    return { kind: 'cancelled', reason: "Your password wasn't accepted, so nothing changed." };
  const logged = await fromLog(deps, request, started);
  if (logged?.kind === 'failed') return logged;
  const said =
    setupFailure(ran.stdout) ?? (lastLine(ran).replace(/^skalet:\s*/, '') || `exit code ${String(ran.code)}`);
  return failed(request.action, said);
}

/** The last line a program said, on stderr else stdout. */
function lastLine(ran: Ran): string {
  const said = ran.stderr.trim() || ran.stdout.trim();
  return (said.split(/\r?\n/).at(-1) ?? '').trim().slice(0, REASON_CHARS);
}

/** Runs `skalet system <action>` for request with the system's own prompt, and says how it ended. */
export async function elevate(deps: ElevateDeps, request: Request): Promise<Outcome> {
  if (!validProgram(deps.binary, deps.platform))
    return failed(request.action, `${deps.binary} isn't a program Skalet can hand to the installer.`);
  const args = systemArgs(request);
  const started = deps.now();
  if (deps.platform === 'darwin') return onMac(deps, request, args, started);
  if (deps.platform === 'win32') return onWindows(deps, request, args, started);
  return onLinux(deps, request, args, started);
}

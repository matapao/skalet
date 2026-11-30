// A Skalet on another computer, as the shell reaches it: over the person's own SSH, with the key they have for it, so
// the other Skalet's launcher and apps stay on that computer's loopback, as every Skalet's do. The shell asks it its
// launcher's address (skalet address), then holds `ssh -D` open: a SOCKS proxy on this computer's loopback that the
// shell's window sends every request through, so a page there names the other computer's 127.0.0.1 and its ports,
// its own origins. Where that Skalet runs as its own user, the shell asks, over the same SSH, for the person's owner's
// token there (skalet owner-token), which it sends only while that launcher proves it holds its hash (service.ts).
// Ending the shell ends the connection, and leaves that Skalet running. No Electron import, so its tests run on plain
// Node.
import { execFile, spawn } from 'node:child_process';
import { createServer, connect } from 'node:net';
import type { Core } from './core.js';
import { launcherOrigin } from './routes.js';

/** How long the other computer may take to answer, and the connection to be up: a slow network's first connection. */
const CONNECT_TIMEOUT_MS = 20_000;
/** How much of what SSH said is kept, to say why a connection failed. */
const SAID_KEPT = 2000;

/** An SSH destination as the person writes it: a host or a name from their SSH config, maybe with its user and its
 *  port (user@host:443, for a network that lets only some ports through). Nothing that SSH would take as an option, or
 *  as more than one argument. */
const DESTINATION =
  /^((?:[A-Za-z0-9._-]{1,64}@)?(?:[A-Za-z0-9](?:[A-Za-z0-9.-]{0,251}[A-Za-z0-9])?|\[[0-9A-Fa-f:.]{2,45}\]))(?::(\d{1,5}))?$/;

/** The destination, if it is one the shell connects to. */
export function sshDestination(value: unknown): string | undefined {
  if (typeof value !== 'string') return undefined;
  const parts = DESTINATION.exec(value);
  const port = parts?.[2];
  if (!parts || (port !== undefined && (Number(port) < 1 || Number(port) > 65_535))) return undefined;
  return value;
}

/** What names a checked destination to ssh: its port as -p, then the user and host alone, after --. */
export function sshTarget(destination: string): string[] {
  const [, host = destination, port] = DESTINATION.exec(destination) ?? [];
  return [...(port ? ['-p', port] : []), '--', host];
}

/** What a connection that can't be made says, besides SSH's own words: a network that keeps its devices apart, or lets
 *  SSH's port through nowhere, has a way around. */
const UNREACHED = /timed out|no route to host|network is unreachable|connection refused|could not resolve/i;
const AROUND =
  ' If this network keeps its devices apart (a guest or office Wi-Fi), put both computers on a private network, a VPN ' +
  "such as Tailscale; if it blocks SSH's port, connect to another port the other computer's SSH listens on (host:443).";

/** The SSH options every connection takes: never a question (a password, a new host's key) the shell can't answer, and
 *  a connection that ends when the other computer stops answering. */
const OPTIONS = ['-o', 'BatchMode=yes', '-o', 'ConnectTimeout=15', '-o', 'ServerAliveInterval=15'];

export type RemoteOptions = {
  /** The SSH destination, checked (sshDestination). */
  destination: string;
  /** The ssh program: SKALET_SSH, else ssh on the PATH. */
  ssh?: string;
  env?: NodeJS.ProcessEnv;
  timeoutMs?: number;
  /** The connection ended without stop(). */
  onExit?: (code: number | null, signal: NodeJS.Signals | null) => void;
};

/** An owner's token as skalet owner-token prints it: base64url, 43 characters for 32 bytes, and never far longer. */
const TOKEN = /^[A-Za-z0-9_-]{16,128}$/;

/** Runs `skalet <command>` at destination over SSH: what it printed, or why it couldn't. */
function remoteSkalet(ssh: string, destination: string, command: string, env: NodeJS.ProcessEnv, timeoutMs: number) {
  return new Promise<string>((resolve, reject) => {
    execFile(
      ssh,
      [...OPTIONS, ...sshTarget(destination), 'skalet', command],
      { env, timeout: timeoutMs, windowsHide: true },
      (error, stdout, stderr) => {
        if (error) {
          const said = why(stderr, error.message);
          const stop = /[.!?]$/.test(said) ? '' : '.';
          const around = UNREACHED.test(said) ? stop + AROUND : '';
          reject(new Error(`${destination} didn't answer: ${said}${around}`));
        } else resolve(stdout.trim());
      },
    );
  });
}

/** What a failed ssh said last, for the person. */
function why(said: string, fallback: string) {
  return said.trim().split('\n').at(-1)?.trim() || fallback;
}

/** A free port on this computer's loopback, for the SOCKS proxy. */
function freePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const server = createServer();
    server.once('error', reject);
    server.listen(0, '127.0.0.1', () => {
      const address = server.address();
      const port = typeof address === 'object' && address ? address.port : 0;
      server.close(() => resolve(port));
    });
  });
}

/** Whether something answers on a loopback port. */
function answers(port: number): Promise<boolean> {
  return new Promise((resolve) => {
    const socket = connect(port, '127.0.0.1');
    socket.once('connect', () => {
      socket.destroy();
      resolve(true);
    });
    socket.once('error', () => resolve(false));
  });
}

/** Connects to the Skalet at destination: its launcher's address, the proxy to reach it through, and stop(). */
export async function connectCore(options: RemoteOptions): Promise<Core> {
  const { destination, env = process.env, timeoutMs = CONNECT_TIMEOUT_MS, onExit } = options;
  const ssh = options.ssh ?? (env.SKALET_SSH || 'ssh');
  const address = await remoteSkalet(ssh, destination, 'address', env, timeoutMs);
  const launcher = launcherOrigin(address);
  if (!launcher) throw new Error(`${destination} answered with no launcher's address: ${address.slice(0, 200)}`);
  // None where that Skalet runs as the person, who then needs none, or where the account holds none.
  const token = await remoteSkalet(ssh, destination, 'owner-token', env, timeoutMs).catch(() => '');
  const ownerToken = TOKEN.test(token) ? token : undefined;
  const port = await freePort();
  const child = spawn(
    ssh,
    [...OPTIONS, '-N', '-o', 'ExitOnForwardFailure=yes', '-D', `127.0.0.1:${port}`, ...sshTarget(destination)],
    {
      env,
      stdio: ['ignore', 'ignore', 'pipe'],
      windowsHide: true,
    },
  );
  let said = '';
  child.stderr.setEncoding('utf8');
  child.stderr.on('data', (text: string) => {
    said = (said + text).slice(-SAID_KEPT);
  });
  let stopping = false;
  const exited = new Promise<void>((resolve) =>
    child.once('exit', (code, signal) => {
      if (!stopping) onExit?.(code, signal);
      resolve();
    }),
  );
  const running = () => child.exitCode === null && child.signalCode === null;
  const stop = async () => {
    if (!running()) return;
    stopping = true;
    child.kill();
    await exited;
  };
  const end = Date.now() + timeoutMs;
  while (!(await answers(port))) {
    if (!running() || Date.now() > end) {
      await stop();
      throw new Error(`The connection to ${destination} didn't open: ${why(said, 'ssh ended')}`);
    }
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  const core: Core = { launcher, owned: false, proxy: `socks5://127.0.0.1:${port}`, stop };
  if (ownerToken) core.ownerToken = ownerToken;
  return core;
}

// What an app's service learns from the Skalet that runs it, read from the environment Skalet gives it
// (internal/apps/env.go): the app's id and version, its folders, where each listener of its manifest listens and where
// people open it, the runtimes it asks for, Spaces' local socket, and the token by which a request is known to have
// come through Skalet's front. An app runs only inside a Skalet: outside one, skaletApp says so.
import { timingSafeEqual } from 'node:crypto';

/** The runtimes a manifest may ask for: the programs that run agents, whose folders Skalet hands over. */
export type RuntimeId = 'claude-code' | 'codex';
/** Who a listener is for: the owner, on the Skalet's own computer, or guests on its network. */
export type Audience = 'owner' | 'lan';
/** Where a listener's service listens, for `server.listen(port, host)`. */
export type Listen = { host: string; port: number };
/** A runtime Skalet hands over: its folder, which holds its sign-in, and its program, where Skalet found one. */
export type RuntimeFolder = { home: string; program: string | undefined };
/** Spaces' local socket (`unix:<path>` or `tcp:127.0.0.1:<port>`) and the app's token on it. */
export type SpacesSocket = { address: string; token: string };
/** A request's headers, as Node's http has them or as a Fetch `Headers` does. */
export type RequestHeaders = Record<string, string | string[] | undefined> | { get(name: string): string | null };

export type SkaletApp = {
  readonly id: string;
  readonly version: string;
  /** The version of the Skalet that runs the app. */
  readonly skalet: string;
  /** The app's installed files. */
  readonly dir: string;
  /** Its data folder: kept across updates, put aside when the app is removed. */
  readonly data: string;
  /** Its private folder, for its credentials: in the account folder, the person's own (0700). */
  readonly private: string;
  /** The system the Skalet runs on, as `darwin/arm64`. */
  readonly platform: string;
  /** The computer's memory, in MB. */
  readonly memoryMB: number;
  /** Spaces' local socket, when the manifest asks for Spaces. */
  readonly spaces: SpacesSocket | undefined;
  /** Where the service listens for a listener of the manifest. */
  listen(listener: string): Listen;
  /** The address people open a listener at: its front's, its origin. */
  url(listener: string): string;
  /** A runtime's folder and program, when the manifest asks for that runtime. */
  runtime(id: RuntimeId): RuntimeFolder | undefined;
  /** Who a request through Skalet's front is for, by its headers; undefined for one that didn't come through it. */
  audience(headers: RequestHeaders): Audience | undefined;
};

/** Thrown where Skalet didn't start the process: an app runs inside a Skalet. */
export class NotInSkalet extends Error {
  override name = 'NotInSkalet';
}

/** The variables a runtime's hand-over sets: its folder's, and its program's. */
const RUNTIMES: Record<RuntimeId, { home: string; program: string }> = {
  'claude-code': { home: 'CLAUDE_CONFIG_DIR', program: 'SKALET_CLAUDE_PATH' },
  codex: { home: 'CODEX_HOME', program: 'SKALET_CODEX_PATH' },
};

/** A listener's name as a variable names it, as Skalet makes it: my-pages is MY_PAGES. */
const variable = (listener: string) => listener.toUpperCase().replaceAll('-', '_');

function header(headers: RequestHeaders, name: string): string | undefined {
  if ('get' in headers && typeof headers.get === 'function') return headers.get(name) ?? undefined;
  const value = (headers as Record<string, string | string[] | undefined>)[name];
  return Array.isArray(value) ? value[0] : value;
}

/** Whether two secrets are the same, in a time that doesn't say how much of them is. */
function same(a: string, b: string) {
  const x = Buffer.from(a);
  const y = Buffer.from(b);
  return x.length === y.length && timingSafeEqual(x, y);
}

/** The app as the Skalet that runs it says, from its environment. */
export function skaletApp(env: NodeJS.ProcessEnv = process.env): SkaletApp {
  const need = (name: string) => {
    const value = env[name];
    if (!value)
      throw new NotInSkalet(
        `${name} isn't set: an app runs inside a Skalet. Install it (skalet install <folder>), or develop it with ` +
          'skalet dev <folder>.',
      );
    return value;
  };
  const id = need('SKALET_APP_ID');
  const token = need('SKALET_PROXY_TOKEN');
  const spaces =
    env.SKALET_SPACES && env.SKALET_SPACES_TOKEN
      ? { address: env.SKALET_SPACES, token: env.SKALET_SPACES_TOKEN }
      : undefined;
  return {
    id,
    version: need('SKALET_APP_VERSION'),
    skalet: need('SKALET_VERSION'),
    dir: need('SKALET_APP_DIR'),
    data: need('SKALET_APP_DATA'),
    private: need('SKALET_APP_PRIVATE'),
    platform: env.SKALET_PLATFORM ?? `${process.platform}/${process.arch}`,
    memoryMB: Number(env.SKALET_MEMORY_MB) || 0,
    spaces,
    listen(listener) {
      const address = env['SKALET_LISTEN_' + variable(listener)];
      const at = address?.lastIndexOf(':') ?? -1;
      const port = address ? Number(address.slice(at + 1)) : Number.NaN;
      if (!address || at < 1 || !Number.isInteger(port) || port < 1 || port > 65_535)
        throw new NotInSkalet(`Skalet gave ${id} no listener named ${listener}: is it one of its manifest's?`);
      return { host: address.slice(0, at), port };
    },
    url(listener) {
      const url = env['SKALET_URL_' + variable(listener)];
      if (!url) throw new NotInSkalet(`Skalet gave ${id} no listener named ${listener}: is it one of its manifest's?`);
      return url;
    },
    runtime(runtime) {
      const names = RUNTIMES[runtime];
      const home = env[names.home];
      return home ? { home, program: env[names.program] || undefined } : undefined;
    },
    audience(headers) {
      const proxy = header(headers, 'x-skalet-proxy');
      if (proxy === undefined || !same(proxy, token)) return undefined;
      const audience = header(headers, 'x-skalet-audience');
      return audience === 'owner' || audience === 'lan' ? audience : undefined;
    },
  };
}

/** Ends the service when the Skalet that started it ends, as Skalet asks (SKALET_EXIT_WITH_STDIN): its stdin closes
 *  then, even when Skalet was killed. */
export function endWithSkalet(
  env: NodeJS.ProcessEnv = process.env,
  input: NodeJS.ReadableStream = process.stdin,
  end: () => void = () => process.exit(0),
) {
  if (env.SKALET_EXIT_WITH_STDIN !== '1') return;
  input.on('end', end);
  input.resume();
}

// What an app's service learns from the Skalet that runs it, read from the environment Skalet gives it
// (internal/apps/env.go): the app's id and version, its folders, where each listener of its manifest listens and where
// people open it, the runtimes it asks for, Spaces' local socket, and the token by which a request is known to have
// come through Skalet's front. Skalet is an app's default host, never its only one: where no Skalet started it (a
// standalone web app, a website's server, an Electron app), the app gives skaletApp what Skalet would have, its
// skalet.json unread, and decides itself who a request is from.
import { timingSafeEqual } from 'node:crypto';
import { totalmem } from 'node:os';
import { readInference, type RuntimeInference } from './inference.ts';
import { StatusReporter, type AppStatus } from './status.ts';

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

/** A listener an app gives itself, standalone: where its service listens, and the address people open it at. */
export type StandaloneListener = Listen & { url: string };

/** What an app gives itself where no Skalet started it, in place of what Skalet would have given it. */
export type Standalone = {
  id: string;
  version: string;
  /** Its own files; the working folder when not said. */
  dir?: string;
  /** Its data folder. */
  data: string;
  /** Its folder for its credentials, which the app keeps private itself. */
  private: string;
  listeners: Record<string, StandaloneListener>;
  /** The runtimes' folders and programs it found itself (the core finds them: @skalet/core/runtime). */
  runtimes?: Partial<Record<RuntimeId, RuntimeFolder>>;
  /** Spaces' local socket, where the app hosts Spaces itself (skalet spaces). */
  spaces?: SpacesSocket;
  /** The inference endpoints' models each runtime may use, as the app sets them up itself (inference.ts). */
  inference?: Partial<Record<RuntimeId, RuntimeInference>>;
};

export type SkaletApp = {
  /** Whether a Skalet started the app; false where it runs on its own, from what it gave skaletApp. */
  readonly inSkalet: boolean;
  readonly id: string;
  readonly version: string;
  /** The version of the Skalet that runs the app; undefined where it runs on its own. */
  readonly skalet: string | undefined;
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
  /** Skalet's local socket, which every app's service gets: to say how it is (status), and for its spaces when the
   *  manifest asks for Spaces. */
  readonly spaces: SpacesSocket | undefined;
  /** Says how the app is now, which the launcher shows as the dot on its box: its work in progress (busy: Working)
   *  and what waits for the person (needs: Needs you, a question or an approval). What it leaves out is 0; where the
   *  app runs on its own, it does nothing. */
  status(status: AppStatus): void;
  /** Where the service listens for a listener of the manifest. */
  listen(listener: string): Listen;
  /** The address people open a listener at: its front's, its origin. */
  url(listener: string): string;
  /** A runtime's folder and program, when the manifest asks for that runtime. */
  runtime(id: RuntimeId): RuntimeFolder | undefined;
  /** The models of the owner's inference endpoints a runtime may use, with its default and each endpoint's key, when
   *  the owner allowed any: the core's AgentRuntime takes it as its `inference`. Undefined: the runtime's own default. */
  inference(id: RuntimeId): RuntimeInference | undefined;
  /** Who a request through Skalet's front is for, by its headers; undefined for one that didn't come through it, and
   *  for every request where the app runs on its own: there is no front, and the app decides who a request is from. */
  audience(headers: RequestHeaders): Audience | undefined;
};

/** Thrown where Skalet didn't start the process and the app gave skaletApp nothing to run with on its own, or where
 *  Skalet's environment lacks what Skalet always gives. */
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

/** A port a listener can listen on. */
const isPort = (port: unknown): port is number =>
  typeof port === 'number' && Number.isInteger(port) && port >= 1 && port <= 65_535;

/** The listeners an app gave itself, each checked: a host, a port, and an http(s) address. */
function listenersOf(id: string, listeners: Record<string, StandaloneListener>) {
  const checked = new Map<string, StandaloneListener>();
  for (const [name, listener] of Object.entries(listeners)) {
    const { host, port, url } = listener;
    let protocol = '';
    try {
      protocol = new URL(url).protocol;
    } catch {
      // checked below: an address that isn't one has no protocol
    }
    if (typeof host !== 'string' || host === '' || !isPort(port) || (protocol !== 'http:' && protocol !== 'https:'))
      throw new TypeError(`${id}'s listener ${name} needs a host, a port from 1 to 65535 and an http(s) address.`);
    checked.set(name, { host, port, url });
  }
  return checked;
}

/** The app as it gave itself, where no Skalet started it. */
function standaloneApp(given: Standalone): SkaletApp {
  const { id, version, data } = given;
  for (const [name, value] of Object.entries({ id, version, data, private: given.private }))
    if (typeof value !== 'string' || value === '')
      throw new TypeError(`An app on its own gives skaletApp its ${name}.`);
  const listeners = listenersOf(id, given.listeners);
  const listener = (name: string) => {
    const found = listeners.get(name);
    if (!found) throw new RangeError(`${id} gave itself no listener named ${name}.`);
    return found;
  };
  return {
    inSkalet: false,
    id,
    version,
    skalet: undefined,
    dir: given.dir ?? process.cwd(),
    data,
    private: given.private,
    platform: `${process.platform}/${process.arch}`,
    memoryMB: Math.floor(totalmem() / 1_048_576),
    spaces: given.spaces,
    listen: (name) => {
      const { host, port } = listener(name);
      return { host, port };
    },
    url: (name) => listener(name).url,
    status: () => undefined,
    runtime: (runtime) => given.runtimes?.[runtime],
    inference: (runtime) => given.inference?.[runtime],
    audience: () => undefined,
  };
}

/** The app as the Skalet that runs it says, from its environment; where no Skalet started it, as the app gives itself
 *  (standalone). Inside a Skalet, Skalet's word is the app's, whatever it gave itself. */
export function skaletApp(env: NodeJS.ProcessEnv = process.env, standalone?: Standalone): SkaletApp {
  if (!env.SKALET_APP_ID) {
    if (standalone) return standaloneApp(standalone);
    throw new NotInSkalet(
      'No Skalet started this app, and it gave skaletApp nothing to run with on its own. Install it (skalet install ' +
        '<folder>), develop it with skalet dev <folder>, or give skaletApp its own folders and listeners (standalone).',
    );
  }
  const need = (name: string) => {
    const value = env[name];
    if (!value) throw new NotInSkalet(`${name} isn't set, though a Skalet started this app: Skalet always sets it.`);
    return value;
  };
  const id = need('SKALET_APP_ID');
  const token = need('SKALET_PROXY_TOKEN');
  const spaces =
    env.SKALET_SPACES && env.SKALET_SPACES_TOKEN
      ? { address: env.SKALET_SPACES, token: env.SKALET_SPACES_TOKEN }
      : undefined;
  // Read as the app starts, so one Skalet didn't write as it does says so at once.
  const inference = readInference(env.SKALET_INFERENCE, env);
  const reporter = new StatusReporter(spaces);
  return {
    inSkalet: true,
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
    inference: (runtime) => inference[runtime],
    status: (status) => reporter.report(status),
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

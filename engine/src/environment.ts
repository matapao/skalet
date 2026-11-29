// What Skalet gives the engine as it starts it, checked: where to listen, its proxy token, its
// private folder, Skalet's owner tools, and the runtimes' folders, which Skalet hands over to an app that asks for them.
// The core reads the runtimes' own variables itself (CLAUDE_CONFIG_DIR, SKALET_CLAUDE_PATH, CODEX_HOME, SKALET_CODEX_PATH).
import { isAbsolute } from 'node:path';
import { readInference, type InferenceSet } from '@skalet/core/runtime';

export interface Environment {
  host: string;
  port: number;
  /** SKALET_PROXY_TOKEN: what every request but the health check carries. */
  proxyToken: string;
  /** SKALET_APP_PRIVATE: the engine's own, in Skalet's account folder. */
  privateFolder: string;
  version: string;
  /** SKALET_EXIT_WITH_STDIN: the engine ends when Skalet closes its stdin. */
  exitWithStdin: boolean;
  /** Skalet's owner tools, an MCP server over Streamable HTTP, and its token. */
  tools: { url: string; token: string };
  /** CLAUDE_CONFIG_DIR and CODEX_HOME, when Skalet handed the runtime over. */
  claudeHome?: string;
  codexHome?: string;
  /** SKALET_INFERENCE, with each endpoint's key from its own variable: the models each runtime may use, by runtime id,
   *  when the owner allowed Skalet's sidebar any; none, and each runtime runs on its own default. */
  inference: Partial<Record<string, InferenceSet>>;
}

/** The shortest proxy token taken: Skalet's are 32 random bytes in base64url, 43 characters. */
const TOKEN_CHARS = 16;

function need(env: NodeJS.ProcessEnv, name: string): string {
  const value = env[name];
  if (!value) throw new Error(`Skalet gives the engine ${name}, and this one has none.`);
  return value;
}

/** A folder Skalet names, as it names them: absolute; anything else is no folder. */
const folder = (value: string | undefined): string | undefined => (value && isAbsolute(value) ? value : undefined);

/** The engine's environment, or an error that names what is missing or wrong. */
export function readEnvironment(env: NodeJS.ProcessEnv): Environment {
  const listen = need(env, 'SKALET_LISTEN_MAIN');
  const at = listen.lastIndexOf(':');
  const host = listen.slice(0, Math.max(at, 0)).replace(/^\[(.*)\]$/, '$1');
  const port = /^\d{1,5}$/.test(listen.slice(at + 1)) ? Number(listen.slice(at + 1)) : 0;
  if (at < 1 || !host || port < 1 || port > 65535) throw new Error(`SKALET_LISTEN_MAIN is host:port, not ${listen}.`);
  const proxyToken = need(env, 'SKALET_PROXY_TOKEN');
  if (proxyToken.length < TOKEN_CHARS) throw new Error(`SKALET_PROXY_TOKEN is shorter than ${TOKEN_CHARS} characters.`);
  const privateFolder = folder(need(env, 'SKALET_APP_PRIVATE'));
  if (!privateFolder) throw new Error('SKALET_APP_PRIVATE is not an absolute path.');
  const url = need(env, 'SKALET_OWNER_TOOLS_URL');
  const tools = URL.parse(url);
  if (!tools || (tools.protocol !== 'http:' && tools.protocol !== 'https:'))
    throw new Error(`SKALET_OWNER_TOOLS_URL is an http address, not ${url}.`);
  const claudeHome = folder(env.CLAUDE_CONFIG_DIR);
  const codexHome = folder(env.CODEX_HOME);
  return {
    host,
    port,
    proxyToken,
    privateFolder,
    version: env.SKALET_VERSION || '0.0.0',
    exitWithStdin: env.SKALET_EXIT_WITH_STDIN === '1',
    tools: { url: tools.href, token: need(env, 'SKALET_OWNER_TOOLS_TOKEN') },
    ...(claudeHome ? { claudeHome } : {}),
    ...(codexHome ? { codexHome } : {}),
    inference: readInference(env.SKALET_INFERENCE, env),
  };
}

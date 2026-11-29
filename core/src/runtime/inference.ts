// Where a run's agent sends its model's requests when not to its own maker: a model of an inference endpoint the
// person added in their host (Skalet's SKALET_INFERENCE: a server on their computer or network, or a company's gateway),
// applied through the agent's own documented settings only, the same way for every endpoint. Claude Code's are its
// ANTHROPIC_BASE_URL, ANTHROPIC_AUTH_TOKEN and model variables (Anthropic supports it on Claude models only: a choice of
// any other says so, `supported: false`, and runs). Codex's are a provider of the host's naming over OpenAI's Responses
// API, its key through `env_key`. With no inference chosen, nothing here changes a run: Claude through Claude Code's
// own sign-in, OpenAI through Codex's.

/** One model of one inference endpoint. */
export interface Inference {
  /** The endpoint, by the host's id for it. */
  provider: string;
  /** The endpoint's name, as the person gave it. */
  name: string;
  /** Its address, which the agents add /v1/... to: http://127.0.0.1:11434, https://gateway.example.com/anthropic. */
  url: string;
  model: string;
  /** Its context window, where the endpoint says it. */
  contextTokens?: number;
  /** Whether the agent's maker supports the agent on it: Anthropic supports Claude Code on Claude models only. */
  supported: boolean;
  /** The endpoint's key, when it takes one: a credential, which reaches only the agent's own client. */
  key?: string;
}

/** What one runtime may use: the models allowed, of which a run picks one, and the default, when there is one. */
export interface InferenceSet {
  default?: Inference;
  allowed: Inference[];
}

/** The provider id Codex is given for an endpoint: one of the host's naming, not one Codex reserves. */
const CODEX_PROVIDER = 'core_local';
/** What a variable holding a key may be named. */
const VARIABLE = /^[A-Z][A-Z0-9_]{0,127}$/;

const isObject = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null && !Array.isArray(value);

/** One model as a host gives it, its key read from the variable it names; or why it isn't one. */
function readOne(value: unknown, where: string, env: NodeJS.ProcessEnv): Inference {
  if (!isObject(value)) throw new Error(`${where} isn't an inference choice`);
  const text = (name: string) => {
    const v = value[name];
    if (typeof v !== 'string' || v === '') throw new Error(`${where}.${name} isn't a string`);
    return v;
  };
  const url = text('url');
  if (!/^https?:\/\/[^/?#@\s]+(\/[^?#\s]*)?$/.test(url)) throw new Error(`${where}.url isn't an endpoint's address`);
  const context = value.contextTokens;
  if (context !== undefined && (!Number.isInteger(context) || (context as number) < 1))
    throw new Error(`${where}.contextTokens isn't a count of tokens`);
  if (typeof value.supported !== 'boolean') throw new Error(`${where}.supported isn't true or false`);
  let key: string | undefined;
  if (value.keyVariable !== undefined) {
    const variable = text('keyVariable');
    if (!VARIABLE.test(variable)) throw new Error(`${where}.keyVariable isn't a variable's name`);
    key = env[variable];
    if (!key) throw new Error(`${where}'s key is in ${variable}, which isn't set`);
  }
  return {
    provider: text('provider'),
    name: text('name'),
    url,
    model: text('model'),
    ...(context === undefined ? {} : { contextTokens: context as number }),
    supported: value.supported,
    ...(key === undefined ? {} : { key }),
  };
}

/**
 * What each runtime may use, by runtime id, from a host's SKALET_INFERENCE and the variables its keys are in (`env`):
 * for each, its default's fields when it has one, and `allowed`. Nothing when it isn't set; it throws on one that isn't
 * as the host writes it.
 */
export function readInference(
  text: string | undefined,
  env: NodeJS.ProcessEnv = {},
): Partial<Record<string, InferenceSet>> {
  if (!text) return {};
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    throw new Error("SKALET_INFERENCE isn't JSON");
  }
  if (!isObject(parsed)) throw new Error("SKALET_INFERENCE isn't an object of runtimes");
  const sets: Partial<Record<string, InferenceSet>> = {};
  for (const [runtime, entry] of Object.entries(parsed)) {
    if (!isObject(entry) || !Array.isArray(entry.allowed))
      throw new Error(`SKALET_INFERENCE.${runtime} has no allowed models`);
    const allowed = entry.allowed.map((one, i) => readOne(one, `SKALET_INFERENCE.${runtime}.allowed[${i}]`, env));
    const set: InferenceSet = { allowed };
    if (entry.model !== undefined) {
      const chosen = readOne(entry, `SKALET_INFERENCE.${runtime}`, env);
      if (!allowed.some((a) => same(a, chosen)))
        throw new Error(`SKALET_INFERENCE.${runtime}'s default isn't one of its allowed models`);
      set.default = chosen;
    }
    sets[runtime] = set;
  }
  return sets;
}

const same = (a: Inference, b: Inference) => a.provider === b.provider && a.url === b.url && a.model === b.model;

/**
 * The model a run uses: the one it asks for, which must be one its runtime was allowed (the host's, with its key),
 * else its runtime's default; none for the agent's own default. A string says why the one asked for can't be used.
 */
export function inferenceFor(
  set: InferenceSet | undefined,
  wanted: Inference | undefined,
): Inference | undefined | string {
  if (!wanted) return set?.default;
  const allowed = set?.allowed.find((a) => same(a, wanted));
  if (!allowed)
    return `${wanted.model} at ${wanted.url} isn't one of the models this runtime may use: the host's settings allow them`;
  return allowed;
}

/**
 * Claude Code's own variables for a model of an endpoint, as its documentation names them: the endpoint as its base
 * address, its key as the token (a placeholder where it takes none: a local server takes any), the model for every role
 * Claude Code has, the model's context, and none of the headers and betas a local server refuses. `remove`: the
 * variables the run must not keep, the person's own key among them.
 */
export function claudeInferenceEnv(i: Inference): { add: Record<string, string>; remove: string[] } {
  const add: Record<string, string> = {
    ANTHROPIC_BASE_URL: i.url,
    ANTHROPIC_AUTH_TOKEN: i.key ?? 'local',
    ANTHROPIC_MODEL: i.model,
    ANTHROPIC_DEFAULT_HAIKU_MODEL: i.model,
    ANTHROPIC_DEFAULT_SONNET_MODEL: i.model,
    ANTHROPIC_DEFAULT_OPUS_MODEL: i.model,
    CLAUDE_CODE_SUBAGENT_MODEL: i.model,
    CLAUDE_CODE_ATTRIBUTION_HEADER: '0',
    CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS: '1',
  };
  if (i.contextTokens) add.CLAUDE_CODE_MAX_CONTEXT_TOKENS = String(i.contextTokens);
  // An endpoint's key never reaches the agent's commands: Claude Code strips credentials from what it starts (Bash,
  // hooks, stdio servers; its documented scrub). It also puts Claude Code in its default mode, so each edit is the
  // person's to allow (claude-report.ts), as measured with Claude Code 2.1.330; without a key there's nothing to hide.
  if (i.key) add.CLAUDE_CODE_SUBPROCESS_ENV_SCRUB = '1';
  return { add, remove: ['ANTHROPIC_API_KEY'] };
}

/** `env` with Claude Code's variables for `i`, those it must not keep taken out; `env` itself when there is none. */
export function withClaudeInference(env: NodeJS.ProcessEnv, i: Inference | undefined): NodeJS.ProcessEnv {
  if (!i) return env;
  const { add, remove } = claudeInferenceEnv(i);
  const out: NodeJS.ProcessEnv = { ...env, ...add };
  for (const name of remove) delete out[name];
  return out;
}

/**
 * Codex's own settings for a model of an endpoint, as its `--config` takes them, the same for every endpoint: a
 * provider of the host's naming over OpenAI's Responses API, the only one Codex speaks, with the variable its key is in
 * (`keyVariable`, which the caller sets in Codex's environment and Codex's commands never get), and the model's
 * context where known.
 */
export function codexInferenceSettings(i: Inference, keyVariable?: string): Record<string, unknown> {
  return {
    model_provider: CODEX_PROVIDER,
    model_providers: {
      [CODEX_PROVIDER]: {
        name: i.name,
        base_url: `${i.url}/v1`,
        wire_api: 'responses',
        ...(keyVariable ? { env_key: keyVariable } : {}),
      },
    },
    ...(i.contextTokens ? { model_context_window: i.contextTokens } : {}),
  };
}

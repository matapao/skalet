// Which models of the owner's inference endpoints an app's runtimes may use, as Skalet gives them: SKALET_INFERENCE,
// and each endpoint's key in the variable it names (SKALET_INFERENCE_KEY_<ID>). For each runtime: its default when the
// owner set one, and the models allowed, of which a node picks one. Read as the core reads them
// (core/src/runtime/inference.ts readInference; test/inference.test.ts holds the two to the same answers), without
// importing the core, so the SDK's root stays light. Hand a runtime's to the core's AgentRuntime as its `inference`: the
// core applies it through the runtime's own settings.

/** One model of one inference endpoint. */
export type InferenceChoice = {
  /** The endpoint, by Skalet's id for it. */
  provider: string;
  /** The endpoint's name, as the owner gave it. */
  name: string;
  /** Its address, which the runtimes add /v1/... to. */
  url: string;
  model: string;
  /** Its context window, where the endpoint says it. */
  contextTokens?: number;
  /** Whether the runtime's maker supports the runtime on it: Anthropic supports Claude Code on Claude models only. */
  supported: boolean;
  /** The endpoint's key, when it takes one: a credential, for the runtime's own client only. */
  key?: string;
};

/** What one runtime may use: its default when there is one, and the models allowed. */
export type RuntimeInference = { default?: InferenceChoice; allowed: InferenceChoice[] };

const VARIABLE = /^[A-Z][A-Z0-9_]{0,127}$/;

const isObject = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null && !Array.isArray(value);

function readOne(value: unknown, where: string, env: NodeJS.ProcessEnv): InferenceChoice {
  if (!isObject(value)) throw new TypeError(`${where} isn't an inference choice`);
  const text = (name: string) => {
    const v = value[name];
    if (typeof v !== 'string' || v === '') throw new TypeError(`${where}.${name} isn't a string`);
    return v;
  };
  const url = text('url');
  if (!/^https?:\/\/[^/?#@\s]+(\/[^?#\s]*)?$/.test(url))
    throw new TypeError(`${where}.url isn't an endpoint's address`);
  const context = value.contextTokens;
  if (context !== undefined && (typeof context !== 'number' || !Number.isInteger(context) || context < 1))
    throw new TypeError(`${where}.contextTokens isn't a count of tokens`);
  if (typeof value.supported !== 'boolean') throw new TypeError(`${where}.supported isn't true or false`);
  let key: string | undefined;
  if (value.keyVariable !== undefined) {
    const variable = text('keyVariable');
    if (!VARIABLE.test(variable)) throw new TypeError(`${where}.keyVariable isn't a variable's name`);
    key = env[variable];
    if (!key) throw new TypeError(`${where}'s key is in ${variable}, which isn't set`);
  }
  return {
    provider: text('provider'),
    name: text('name'),
    url,
    model: text('model'),
    ...(context === undefined ? {} : { contextTokens: context }),
    supported: value.supported,
    ...(key === undefined ? {} : { key }),
  };
}

const same = (a: InferenceChoice, b: InferenceChoice) =>
  a.provider === b.provider && a.url === b.url && a.model === b.model;

/** SKALET_INFERENCE read, each key from the variable it names in env: each runtime's default and allowed models;
 *  nothing when it isn't set. It throws on one that isn't as Skalet writes it. */
export function readInference(
  text: string | undefined,
  env: NodeJS.ProcessEnv = {},
): Partial<Record<string, RuntimeInference>> {
  if (!text) return {};
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    throw new TypeError("SKALET_INFERENCE isn't JSON");
  }
  if (!isObject(parsed)) throw new TypeError("SKALET_INFERENCE isn't an object of runtimes");
  const sets: Partial<Record<string, RuntimeInference>> = {};
  for (const [runtime, entry] of Object.entries(parsed)) {
    if (!isObject(entry) || !Array.isArray(entry.allowed))
      throw new TypeError(`SKALET_INFERENCE.${runtime} has no allowed models`);
    const allowed = entry.allowed.map((one, i) => readOne(one, `SKALET_INFERENCE.${runtime}.allowed[${i}]`, env));
    const set: RuntimeInference = { allowed };
    if (entry.model !== undefined) {
      const chosen = readOne(entry, `SKALET_INFERENCE.${runtime}`, env);
      if (!allowed.some((a) => same(a, chosen)))
        throw new TypeError(`SKALET_INFERENCE.${runtime}'s default isn't one of its allowed models`);
      set.default = chosen;
    }
    sets[runtime] = set;
  }
  return sets;
}

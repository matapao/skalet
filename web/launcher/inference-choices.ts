// What the Inference settings work out, with no page: which runtimes an endpoint serves, which of its models each
// runtime may be given, Claude Code's own on models that aren't Claude, the choices an app's form sends, and the
// guides to common servers' addresses. Skalet looks for no server itself: the owner adds an endpoint by its address.

export type RuntimeId = 'claude-code' | 'codex';
export type Formats = { anthropicMessages: boolean; openaiResponses: boolean; chatCompletions: boolean };
type Model = { id: string; contextTokens?: number };
export type Endpoint = {
  id: string;
  name: string;
  url: string;
  key: boolean;
  formats: Formats;
  models: Model[];
  checkedAt: string;
  problem?: string;
};
/** A model as an app's runtime is given it (internal/inference/given.go). */
export type Given = {
  provider: string;
  name: string;
  url: string;
  model: string;
  contextTokens?: number;
  supported: boolean;
  keyVariable?: string;
};
export type Choice = { endpoint: string; model: string };

export const RUNTIME_NAMES: Record<RuntimeId, string> = { 'claude-code': 'Claude Code', codex: 'Codex' };

/** The format each runtime's own client speaks, which an endpoint must speak for it: Skalet translates none. */
const FORMAT_OF: Record<RuntimeId, keyof Formats> = { 'claude-code': 'anthropicMessages', codex: 'openaiResponses' };

/** What Claude Code's options on a model that isn't Claude say: Anthropic supports Claude Code on Claude models only. */
export const NOT_SUPPORTED = 'Not supported by Anthropic';

/** Whether a runtime's maker supports it on a model, as Skalet says it (internal/inference/store.go Supported). */
export function supportedOn(runtime: RuntimeId, model: string): boolean {
  return runtime !== 'claude-code' || model.toLowerCase().startsWith('claude');
}

/** Which runtimes an endpoint serves, in words: by the formats its last check found. */
export function serves(formats: Formats): string {
  const both = formats.anthropicMessages && formats.openaiResponses;
  if (both) return 'Serves Claude Code and Codex.';
  if (formats.anthropicMessages) return 'Serves Claude Code (Anthropic Messages).';
  if (formats.openaiResponses) return 'Serves Codex (OpenAI Responses).';
  if (formats.chatCompletions)
    return 'Serves neither: it speaks only OpenAI Chat Completions, which neither runtime speaks.';
  return 'Serves neither: nothing either runtime speaks was found.';
}

/** One model a runtime may be given: of which endpoint, and whether its maker supports the runtime on it. */
export type Option = { endpoint: string; endpointName: string; model: string; supported: boolean };

/** The models a runtime may be given: those of each endpoint that speaks its format. */
export function optionsFor(runtime: RuntimeId, endpoints: readonly Endpoint[]): Option[] {
  return endpoints
    .filter((e) => e.formats[FORMAT_OF[runtime]])
    .flatMap((e) =>
      e.models.map((m) => ({
        endpoint: e.id,
        endpointName: e.name,
        model: m.id,
        supported: supportedOn(runtime, m.id),
      })),
    );
}

/** A choice's key, to tell one from another in a form. */
export const choiceKey = (c: Choice) => `${c.endpoint}\u0000${c.model}`;

/** The body that sets an app's choices (schemas/inference-app.schema.json): for each runtime, its allowed models and
 *  its default, which must be one of them; none, and the runtime keeps its own. */
export function appBody(picked: Partial<Record<RuntimeId, { allowed: Choice[]; default: Choice | null }>>): {
  runtimes: Partial<Record<RuntimeId, { allowed: Choice[]; default: Choice | null }>>;
} {
  const runtimes: Partial<Record<RuntimeId, { allowed: Choice[]; default: Choice | null }>> = {};
  for (const [runtime, choice] of Object.entries(picked) as [
    RuntimeId,
    { allowed: Choice[]; default: Choice | null },
  ][]) {
    const fallback = choice.default && choice.allowed.some((c) => choiceKey(c) === choiceKey(choice.default as Choice));
    runtimes[runtime] = { allowed: choice.allowed, default: fallback ? choice.default : null };
  }
  return { runtimes };
}

/** A guide to a server the owner may run: the address to add, which runtimes it serves, and what it needs for agents. */
export type Guide = { name: string; address: string; serves: string; notes: string };

/** Agents need more than a model that answers: tool calls and a long context. */
export const SIZES =
  'Agents need a model of about 30B parameters with a context of 64K tokens or more, and good tool calling; a ' +
  'small model shows only that the wiring works.';

/** The common servers, as each one's own documentation has its address. Skalet installs none of them. */
export const GUIDES: readonly Guide[] = [
  {
    name: 'Ollama',
    address: 'http://127.0.0.1:11434',
    serves: 'Claude Code and Codex',
    notes: 'Fetch a model with ollama pull, and give it a context of 64K or more (OLLAMA_CONTEXT_LENGTH).',
  },
  {
    name: 'llama.cpp (llama-server)',
    address: 'http://127.0.0.1:9931',
    serves: 'Claude Code and Codex',
    notes: 'Older builds listen on 8080. Tool calls need --jinja (on by default now); give it -c 65536.',
  },
  {
    name: 'vLLM',
    address: 'http://127.0.0.1:8000',
    serves: 'Claude Code and Codex',
    notes: 'Start it with --enable-auto-tool-choice and its model’s --tool-call-parser; a served name without "/".',
  },
  {
    name: 'LM Studio',
    address: 'http://127.0.0.1:1234',
    serves: 'Claude Code and Codex',
    notes: 'Turn on its server (Developer, or lms server start).',
  },
  {
    name: 'LocalAI',
    address: 'http://127.0.0.1:8080',
    serves: 'Claude Code and Codex',
    notes: 'Its API key, when it has one set, is the endpoint’s key.',
  },
  {
    name: 'SGLang',
    address: 'http://127.0.0.1:30000',
    serves: 'Claude Code; Codex for gpt-oss models',
    notes: 'Tool calls need --tool-call-parser.',
  },
  {
    name: 'Foundry Local',
    address: 'the address foundry service status gives',
    serves: 'Codex',
    notes: 'Its port changes: run foundry service status for it.',
  },
  {
    name: 'A company’s gateway',
    address: 'its https address, with the path it serves under',
    serves: 'Claude Code on Claude models; Codex where it serves OpenAI Responses',
    notes: 'Its key or token is the endpoint’s key. A gateway in front of Claude is supported by Anthropic.',
  },
];

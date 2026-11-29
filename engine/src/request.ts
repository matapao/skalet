// The body of POST /turns, checked strictly: a JSON object of a turn's own fields only, each as it must be, or it is
// refused with the reason. Skalet's launcher makes it from the sidebar's request, adding Skalet's id for the turn.
import { effortsOf, RUNTIME_IDS, isRuntimeId, isTier, type RuntimeId } from './runtimes.ts';

/** Skalet's id for a turn (it makes 16 hex digits): it names the turn's folder and its owner tools' address. */
const TURN_ID = /^[a-z0-9]{8,32}$/;
/** The most a prompt holds, in characters as JSON Schema counts them (code points): the sidebar's own limit. */
export const PROMPT_CHARS = 8000;
/**
 * A session to resume, as the core reports one (both agents name theirs by a UUID) and as an agent's command line takes
 * it: never an option, so a letter or a digit first; at most as long as Skalet's sidebar lets one be.
 */
const SESSION_ID = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/;

const FIELDS = new Set(['turn', 'runtime', 'prompt', 'model', 'effort', 'session']);

export interface TurnRequest {
  turn: string;
  runtime: RuntimeId;
  prompt: string;
  /** A tier, or '' for the runtime's own default. */
  model: string;
  /** One of the runtime's efforts, or '' for its own default. */
  effort: string;
  /** A the core session to resume, or '' for a new one. */
  session: string;
}

type Parsed = { ok: true; request: TurnRequest } | { ok: false; error: string };

const refuse = (error: string): Parsed => ({ ok: false, error });

/** A string's length in characters as JSON Schema counts them, as Skalet's own validator does: a surrogate pair is one. */
function characters(text: string): number {
  let count = 0;
  for (let at = 0; at < text.length; at += (text.codePointAt(at) ?? 0) > 0xffff ? 2 : 1) count += 1;
  return count;
}

/** A turn's request from its JSON body, or why it isn't one. */
export function parseTurn(body: unknown): Parsed {
  if (typeof body !== 'object' || body === null || Array.isArray(body)) return refuse('A turn is a JSON object.');
  const fields = new Map<string, unknown>(Object.entries(body));
  const other = [...fields.keys()].find((name) => !FIELDS.has(name));
  if (other !== undefined) return refuse(`${JSON.stringify(other)} isn't a field of a turn.`);
  // An optional field: '' when it isn't there, null when it is there but isn't a string (JSON's null among them).
  const optional = (name: string): string | null => {
    const value = fields.has(name) ? fields.get(name) : '';
    return typeof value === 'string' ? value : null;
  };

  const turn = fields.get('turn');
  if (typeof turn !== 'string' || !TURN_ID.test(turn))
    return refuse("turn is Skalet's id for the turn: 8 to 32 lowercase letters and digits.");
  const runtime = fields.get('runtime');
  if (typeof runtime !== 'string' || !isRuntimeId(runtime))
    return refuse(`runtime is one of ${RUNTIME_IDS.join(', ')}.`);
  const prompt = fields.get('prompt');
  if (typeof prompt !== 'string') return refuse("prompt is the owner's request, as text.");
  const length = characters(prompt);
  if (length < 1 || length > PROMPT_CHARS)
    return refuse(`prompt holds 1 to ${PROMPT_CHARS} characters, not ${length}.`);
  const model = optional('model');
  if (model === null || (model !== '' && !isTier(model)))
    return refuse("model is a tier, fast, balanced or strong, or empty for the runtime's default.");
  const effort = optional('effort');
  const efforts = effortsOf(runtime);
  if (effort === null || (effort !== '' && !efforts.includes(effort)))
    return refuse(`effort is one of ${efforts.join(', ')} for this runtime, or empty for its default.`);
  const session = optional('session');
  if (session === null || (session !== '' && !SESSION_ID.test(session)))
    return refuse('session is a session to resume, as a turn reported it, or empty for a new one.');
  return { ok: true, request: { turn, runtime, prompt, model, effort, session } };
}

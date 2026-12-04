// JSON-RPC 2.0 as the Spaces client speaks it, one message per text frame: requests and notifications out; results,
// errors and notifications in. Anything that isn't a well-formed message from Skalet is ignored. SpaceError carries a
// refusal.
import { ERROR } from './protocol.ts';

/**
 * Why something failed: code is the word Skalet put in an error's data.code (expired, full, forbidden, closed…),
 * or the client's own: connection (the socket closed or never answered), ended (the space is over), invalid (a bad
 * link).
 */
export class SpaceError extends Error {
  override readonly name = 'SpaceError';
  readonly code: string;
  /** The JSON-RPC error code, for an error from Skalet. */
  readonly rpc: number | undefined;

  constructor(code: string, message: string, rpc?: number) {
    super(message);
    this.code = code;
    this.rpc = rpc;
  }
}

/** What Skalet sent and this client can't read: a newer Skalet's, or not Skalet's. */
export function unreadable(what: string): SpaceError {
  return new SpaceError('protocol', 'Spaces: Skalet sent a ' + what + ' this client cannot read.');
}

type Incoming =
  | { readonly kind: 'result'; readonly id: number; readonly result: unknown }
  | { readonly kind: 'error'; readonly id: number; readonly error: SpaceError }
  | { readonly kind: 'notification'; readonly method: string; readonly params: Record<string, unknown> };

export function request(id: number, method: string, params?: unknown): string {
  return JSON.stringify(params === undefined ? { jsonrpc: '2.0', id, method } : { jsonrpc: '2.0', id, method, params });
}

/** space.act, around an action already in JSON text. */
export function actMessage(seq: number, action: string): string {
  return '{"jsonrpc":"2.0","method":"space.act","params":{"seq":' + seq + ',"action":' + action + '}}';
}

/** space.send, around data already in JSON text. */
export function sendMessage(to: 'all' | 'leader' | number, channel: number, data: string): string {
  const params = '{"to":' + JSON.stringify(to) + ',"channel":' + channel + ',"data":' + data + '}';
  return '{"jsonrpc":"2.0","method":"space.send","params":' + params + '}';
}

const WORDS = new Map<number, string>(Object.entries(ERROR).map(([word, code]) => [code, word]));

function toError(value: unknown): SpaceError {
  const e = record(value);
  const rpc = typeof e?.code === 'number' ? e.code : ERROR.protocol;
  const data = record(e?.data);
  const word = typeof data?.code === 'string' ? data.code : (WORDS.get(rpc) ?? 'protocol');
  const message = typeof e?.message === 'string' && e.message ? e.message : 'Skalet refused this (' + word + ').';
  return new SpaceError(word, message, rpc);
}

export function record(value: unknown): Record<string, unknown> | null {
  const plain = value !== null && typeof value === 'object' && !Array.isArray(value);
  return plain ? (value as Record<string, unknown>) : null;
}

/** One message from Skalet, or null for anything else. */
export function parse(text: string): Incoming | null {
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch {
    return null;
  }
  const m = record(value);
  if (!m || m.jsonrpc !== '2.0') return null;
  if (typeof m.method === 'string') {
    if ('id' in m) return null; // Skalet sends no requests
    return { kind: 'notification', method: m.method, params: record(m.params) ?? {} };
  }
  if (typeof m.id !== 'number') return null;
  if ('error' in m) return { kind: 'error', id: m.id, error: toError(m.error) };
  if ('result' in m) return { kind: 'result', id: m.id, result: m.result };
  return null;
}

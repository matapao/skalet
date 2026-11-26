// The engine's HTTP API, which Skalet's launcher reaches on its behalf. Every request carries Skalet's proxy token
// (x-skalet-proxy) but GET /health, which Skalet's health check asks without one. JSON both ways, errors as {error}; a
// turn answers as server-sent events until it ends (turns.ts).
import { timingSafeEqual } from 'node:crypto';
import { createServer, type IncomingMessage, type Server, type ServerResponse } from 'node:http';
import type { Harnesses } from './harnesses.ts';
import { parseTurn } from './request.ts';
import type { Turns } from './turns.ts';

/** The largest body a request sends: a turn's, its prompt of PROMPT_CHARS at six bytes a character escaped, and the rest. */
const BODY_BYTES = 64 * 1024;
/** DELETE /turns/<turn>, by Skalet's id for the turn. */
const TURN_PATH = /^\/turns\/([a-z0-9]{8,32})$/;

export interface ApiOptions {
  /** Skalet's proxy token: SKALET_PROXY_TOKEN. */
  token: string;
  harnesses: Harnesses;
  turns: Turns;
  log?: (line: string) => void;
}

function reply(response: ServerResponse, status: number, body: unknown, headers: Record<string, string> = {}): void {
  response.writeHead(status, {
    'content-type': 'application/json; charset=utf-8',
    'cache-control': 'no-store',
    'x-content-type-options': 'nosniff',
    ...headers,
  });
  response.end(JSON.stringify(body));
}

const refuse = (response: ServerResponse, status: number, error: string, headers?: Record<string, string>) =>
  reply(response, status, { error }, headers);

/** Whether a request came through Skalet: its proxy token, compared in constant time. */
function throughSkalet(request: IncomingMessage, token: Buffer): boolean {
  const given = request.headers['x-skalet-proxy'];
  if (typeof given !== 'string') return false;
  const bytes = Buffer.from(given);
  return bytes.length === token.length && timingSafeEqual(bytes, token);
}

/** A request's body, or null when it is larger than BODY_BYTES: the rest is read to its end, and dropped. */
function readBody(request: IncomingMessage): Promise<Buffer | null> {
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = [];
    let size = 0;
    request.on('data', (chunk: Buffer) => {
      size += chunk.length;
      if (size <= BODY_BYTES) chunks.push(chunk);
    });
    request.on('end', () => resolve(size > BODY_BYTES ? null : Buffer.concat(chunks)));
    request.on('error', reject);
    // Once it has ended this changes nothing; before, its client went away in the middle of it.
    request.on('close', () => reject(new Error('The request ended before its body did.')));
  });
}

/** A body as JSON: UTF-8, sent as application/json; undefined when it isn't (JSON has no undefined of its own). */
function jsonOf(request: IncomingMessage, body: Buffer): unknown {
  const type = (request.headers['content-type'] ?? '').split(';', 1)[0]?.trim().toLowerCase();
  if (type !== 'application/json') return undefined;
  try {
    return JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(body));
  } catch {
    return undefined;
  }
}

async function startTurn(o: ApiOptions, request: IncomingMessage, response: ServerResponse): Promise<void> {
  const body = await readBody(request);
  if (body === null) return refuse(response, 400, `A turn's body is at most ${BODY_BYTES} bytes.`);
  const json = jsonOf(request, body);
  if (json === undefined) return refuse(response, 400, 'A turn is sent as JSON, in UTF-8, as application/json.');
  const parsed = parseTurn(json);
  if (!parsed.ok) return refuse(response, 400, parsed.error);
  const refused = o.turns.refused(parsed.request.turn);
  if (refused) return refuse(response, refused.status, refused.error);
  return o.turns.run(parsed.request, response);
}

async function route(o: ApiOptions, token: Buffer, request: IncomingMessage, response: ServerResponse): Promise<void> {
  const path = (request.url ?? '/').split('?', 1)[0] ?? '/';
  const method = request.method ?? '';
  // Skalet's health check, which carries no token, and says nothing but that the engine answers.
  if (path === '/health' && method === 'GET') return reply(response, 200, { ok: true });
  if (!throughSkalet(request, token)) return refuse(response, 403, 'Through Skalet only.');
  const only = (allowed: string) => refuse(response, 405, `${path} takes ${allowed}.`, { allow: allowed });
  if (path === '/health') return only('GET');
  if (path === '/harnesses') {
    if (method !== 'GET') return only('GET');
    return reply(response, 200, { harnesses: await o.harnesses.views() });
  }
  if (path === '/turns') return method === 'POST' ? startTurn(o, request, response) : only('POST');
  if (path.startsWith('/turns/')) {
    if (method !== 'DELETE') return only('DELETE');
    const turn = TURN_PATH.exec(path)?.[1];
    if (turn === undefined || !o.turns.cancel(turn)) return refuse(response, 404, 'No such turn is under way.');
    response.writeHead(204).end();
    return undefined;
  }
  return refuse(response, 404, `There is no ${path} here.`);
}

/** The engine's server: it answers each request, and says what went wrong with one it couldn't. */
export function engineServer(o: ApiOptions): Server {
  const token = Buffer.from(o.token);
  return createServer({ noDelay: true }, (request, response) => {
    route(o, token, request, response).catch((err: unknown) => {
      o.log?.(
        `${request.method ?? ''} ${request.url ?? ''} failed: ${err instanceof Error ? err.message : String(err)}`,
      );
      if (!response.headersSent) refuse(response, 500, "The engine couldn't complete that request.");
      else response.end();
    });
  });
}

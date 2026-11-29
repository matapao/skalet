// An app's tools, served for Skalet: the functions its skalet.json declares (tools), answered at POST <path>/<name> for
// Skalet alone, which calls them with its proxy token and says who calls (x-skalet-origin, which no front passes on).
// Each input is checked against the tool's own schema file, as Skalet checked it before calling, and the function's
// answer goes back as JSON. The app writes no MCP: Skalet offers its tools to agents itself.
import { readFileSync } from 'node:fs';
import type { IncomingMessage, ServerResponse } from 'node:http';
import path from 'node:path';
import type { SkaletApp } from './app.ts';
import { compileSchema, type Check } from './schema.ts';

/** The largest input read, in bytes: Skalet's own bound on a call's input, so nothing larger ever comes from it. */
const INPUT_MAX = 1 << 20;

/** Who calls a tool, as Skalet says: `owner-agent` for the owner's agents, through skalet mcp. */
export type ToolCall = { readonly origin: string };
/** A tool: a function of its input, already checked against its schema, and who calls; its answer goes back as JSON. */
export type ToolFunction = (input: Record<string, unknown>, call: ToolCall) => unknown;
/** Thrown by a tool that won't do what it was asked: its message goes to the agent, through Skalet, on one line. */
export class ToolRefusal extends Error {
  override name = 'ToolRefusal';
}
/** An app's tools, as its service answers them. */
export type AppTools = {
  /** Where the service answers them: skalet.json's tools.path. */
  readonly path: string;
  /** The declared tools' names. */
  readonly names: readonly string[];
  /** Answers a request to the tools and says true, or says false for any other request, which is the app's own. */
  handle(request: IncomingMessage, response: ServerResponse): Promise<boolean>;
};

type Declared = { tools?: { path?: unknown; list?: unknown } };
const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);

/** The tools skalet.json declares, each with its input's check read from its schema file within the app's folder. */
function declared(dir: string): { prefix: string; path: string; checks: Map<string, Check> } {
  const manifest = JSON.parse(readFileSync(path.join(dir, 'skalet.json'), 'utf8')) as Declared;
  const { path: at, list } = manifest.tools ?? {};
  if (typeof at !== 'string' || !Array.isArray(list))
    throw new Error('skalet.json declares no tools (tools.path, tools.list)');
  const checks = new Map<string, Check>();
  for (const tool of list) {
    if (!isObject(tool) || typeof tool.name !== 'string' || typeof tool.input !== 'string')
      throw new Error('skalet.json: each tool has a name and an input');
    const file = path.resolve(dir, tool.input);
    if (!file.startsWith(path.resolve(dir) + path.sep))
      throw new Error(`skalet.json: ${tool.name}'s input is outside the app`);
    checks.set(tool.name, compileSchema(JSON.parse(readFileSync(file, 'utf8')) as unknown));
  }
  return { prefix: at + '/', path: at, checks };
}

function reply(response: ServerResponse, status: number, body: unknown) {
  response.statusCode = status;
  response.setHeader('content-type', 'application/json');
  response.setHeader('cache-control', 'no-store');
  response.end(JSON.stringify(body ?? null));
}

/** The request's body, or undefined past INPUT_MAX. */
async function body(request: IncomingMessage): Promise<string | undefined> {
  const chunks: Buffer[] = [];
  let size = 0;
  for await (const chunk of request) {
    const data = Buffer.isBuffer(chunk) ? chunk : Buffer.from(String(chunk));
    size += data.length;
    if (size > INPUT_MAX) return undefined;
    chunks.push(data);
  }
  return Buffer.concat(chunks).toString('utf8');
}

/** The app's tools, from its skalet.json and the functions given for them: each declared tool needs its function, and
 *  each function a declared tool. A request is answered only when Skalet makes it: its proxy token (checked in constant
 *  time by `app.audience`) and who calls. On its own, where no Skalet calls, an app calls its functions itself. */
export function appTools(app: SkaletApp, functions: Record<string, ToolFunction>): AppTools {
  const { prefix, path: at, checks } = declared(app.dir);
  const names = [...checks.keys()];
  const missing = names.filter((n) => typeof functions[n] !== 'function');
  const extra = Object.keys(functions).filter((n) => !checks.has(n));
  if (missing.length || extra.length)
    throw new Error(
      `appTools: ${[missing.length ? `no function for ${missing.join(', ')}` : '', extra.length ? `${extra.join(', ')} not declared in skalet.json` : ''].filter(Boolean).join('; ')}`,
    );
  return {
    path: at,
    names,
    async handle(request, response) {
      const pathname = new URL(request.url ?? '/', 'http://app').pathname;
      if (!pathname.startsWith(prefix)) return false;
      const name = pathname.slice(prefix.length);
      const check = checks.get(name);
      const run = functions[name];
      if (!check || !run) return (reply(response, 404, { error: `No tool ${name}.` }), true);
      if (request.method !== 'POST') return (reply(response, 405, { error: 'A tool takes POST.' }), true);
      const origin = request.headers['x-skalet-origin'];
      if (app.audience(request.headers) !== 'owner' || typeof origin !== 'string' || !origin)
        return (reply(response, 403, { error: "Only Skalet calls this app's tools." }), true);
      const text = await body(request);
      if (text === undefined) return (reply(response, 413, { error: 'The input is too large.' }), true);
      let input: unknown;
      try {
        input = JSON.parse(text);
      } catch {
        return (reply(response, 400, { error: "The input isn't JSON." }), true);
      }
      const failed = check(input);
      if (failed !== undefined || !isObject(input))
        return (reply(response, 400, { error: `The input isn't right: ${failed ?? 'expected an object'}` }), true);
      try {
        reply(response, 200, await run(input, { origin }));
      } catch (error) {
        if (error instanceof ToolRefusal) reply(response, 422, { error: error.message });
        else reply(response, 500, { error: 'The tool failed.' });
      }
      return true;
    },
  };
}

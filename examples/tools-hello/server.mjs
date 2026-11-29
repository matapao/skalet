// @ts-check
// A small service that declares two tools (skalet.json's tools): plain functions at POST /.tools/<name>, which only
// Skalet calls, with its proxy token and who calls (x-skalet-origin); no front passes a request there on. It writes no
// MCP: Skalet offers the tools to agents itself. It listens where Skalet says, answers only what came through Skalet,
// and ends when Skalet closes its stdin. (An app on the SDK gets this from appTools; this one has no dependencies.)
import { timingSafeEqual } from 'node:crypto';
import { createServer } from 'node:http';

const env = process.env;
const token = Buffer.from(env.SKALET_PROXY_TOKEN ?? '');
/** @type {{ text: string, by: string }[]} */
const notes = [];

/** The app's tools: each a function of its input and who calls. */
const tools = {
  add_note: (/** @type {{ text: string }} */ input, /** @type {string} */ origin) => {
    notes.push({ text: input.text, by: origin });
    return { added: notes.length };
  },
  list_notes: () => ({ notes }),
};

/** Whether a request came from Skalet: its proxy token, compared in constant time. */
function fromSkalet(/** @type {string | string[] | undefined} */ said) {
  const given = Buffer.from(typeof said === 'string' ? said : '');
  return token.length > 0 && given.length === token.length && timingSafeEqual(given, token);
}

const server = createServer((request, response) => {
  if (request.url === '/health') {
    response.end('ok');
    return;
  }
  if (!fromSkalet(request.headers['x-skalet-proxy'])) {
    response.statusCode = 403;
    response.end('Through Skalet only.');
    return;
  }
  const name = request.url?.startsWith('/.tools/') ? request.url.slice('/.tools/'.length) : undefined;
  const origin = request.headers['x-skalet-origin'];
  if (name !== undefined) {
    const tool = name === 'add_note' || name === 'list_notes' ? tools[name] : undefined;
    if (!tool || request.method !== 'POST' || typeof origin !== 'string') {
      response.statusCode = 404;
      response.end();
      return;
    }
    let body = '';
    request.on('data', (chunk) => (body += chunk));
    request.on('end', () => {
      response.setHeader('content-type', 'application/json');
      response.end(JSON.stringify(tool(JSON.parse(body), origin)));
    });
    return;
  }
  response.setHeader('content-type', 'text/html; charset=utf-8');
  response.end('<!doctype html><title>Tools hello</title><h1>Tools hello</h1><p>' + notes.length + ' notes.</p>');
});

const [host, port] = (env.SKALET_LISTEN_MAIN ?? '127.0.0.1:0').split(':');
server.listen(Number(port), host);
if (env.SKALET_EXIT_WITH_STDIN === '1') {
  process.stdin.on('end', () => process.exit(0));
  process.stdin.resume();
}

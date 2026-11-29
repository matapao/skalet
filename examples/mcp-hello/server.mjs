// @ts-check
// A small service that publishes its own MCP server (skalet.json's mcp), which agents reach at its front: a stub that
// introduces itself and lists one tool. Skalet passes no tool of it on; it serves the app's skills and its payload
// format beside it. It listens where Skalet says, answers only what came through Skalet's front, and ends when Skalet
// closes its stdin.
import { createServer } from 'node:http';

const env = process.env;
const token = env.SKALET_PROXY_TOKEN ?? '';

/** One JSON-RPC answer of the stub's MCP server. */
function answer(/** @type {{ id?: unknown, method?: string }} */ message) {
  if (message.method === 'initialize')
    return {
      protocolVersion: '2025-11-25',
      capabilities: { tools: {} },
      serverInfo: { name: 'mcp-hello', version: '0.1.0' },
    };
  if (message.method === 'tools/list')
    return { tools: [{ name: 'add_note', description: 'Add a note.', inputSchema: { type: 'object' } }] };
  if (message.method === 'ping') return {};
  return undefined;
}

const server = createServer((request, response) => {
  if (request.url === '/health') {
    response.end('ok');
    return;
  }
  if (request.headers['x-skalet-proxy'] !== token) {
    response.statusCode = 403;
    response.end('Through Skalet only.');
    return;
  }
  if (request.url === '/mcp' && request.method === 'POST') {
    let body = '';
    request.on('data', (chunk) => (body += chunk));
    request.on('end', () => {
      /** @type {{ id?: unknown, method?: string }} */
      let message = {};
      try {
        message = JSON.parse(body);
      } catch {
        // answered below as a request it doesn't know
      }
      const result = answer(message);
      response.setHeader('content-type', 'application/json');
      response.end(
        JSON.stringify(
          result === undefined
            ? { jsonrpc: '2.0', id: message.id ?? null, error: { code: -32601, message: 'No such method.' } }
            : { jsonrpc: '2.0', id: message.id ?? null, result },
        ),
      );
    });
    return;
  }
  response.setHeader('content-type', 'text/html; charset=utf-8');
  response.end('<!doctype html><title>MCP hello</title><h1>MCP hello</h1><p>Its MCP server is at /mcp.</p>');
});

const [host, port] = (env.SKALET_LISTEN_MAIN ?? '127.0.0.1:0').split(':');
server.listen(Number(port), host);
if (env.SKALET_EXIT_WITH_STDIN === '1') {
  process.stdin.on('end', () => process.exit(0));
  process.stdin.resume();
}

// Shared by the tests: an MCP client for a session's endpoint, a raw HTTP request to it, and Chromium.
import http from 'node:http';
import { createRequire } from 'node:module';
import { Client, StreamableHTTPClientTransport } from '@modelcontextprotocol/client';
import type { BrowserType } from 'playwright';

export async function mcpClient(url: string, requestInit?: RequestInit) {
  const mcp = new Client({ name: 'test', version: '1' });
  await mcp.connect(new StreamableHTTPClientTransport(new URL(url), requestInit ? { requestInit } : {}));
  const call = async (name: string, args: Record<string, unknown>) => {
    const r = (await mcp.callTool({ name, arguments: args })) as { content: { text: string }[]; isError?: boolean };
    return { ok: !r.isError, text: r.content[0]?.text ?? '' };
  };
  const json = async (name: string, args: Record<string, unknown>) => {
    const r = await call(name, args);
    if (!r.ok) throw new Error(r.text);
    return JSON.parse(r.text) as Record<string, unknown>;
  };
  return { mcp, call, json };
}

/** GET a raw path, exactly as given (no URL parsing on this side), with the headers given (the origin's Host unless
 *  they name another). */
export function getRaw(origin: string, rawPath: string, headers: Record<string, string> = {}): Promise<number> {
  const u = new URL(origin);
  return new Promise((resolve, reject) => {
    http
      .get({ host: '127.0.0.1', port: u.port, path: rawPath, headers: { host: u.host, ...headers } }, (res) => {
        res.resume();
        resolve(res.statusCode ?? 0);
      })
      .on('error', reject);
  });
}

// playwright is a dev dependency here, loaded the CommonJS way
export const chromium: BrowserType = createRequire(import.meta.url)('playwright').chromium;

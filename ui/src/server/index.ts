// @skalet/ui/server: the MCP provider an agent drives its window's UI through, for a Node backend or an Electron main
// process, and the host's side of MCP Apps. One loopback MCP endpoint (Streamable HTTP) for every session, each session
// behind a token of its own: in the URL's path, or as a bearer token on /mcp, so it stays out of URL logs; revoked when
// the session closes. A session serves A2UI alone (tools.ts): the surfaces, their data and the flow are the agent's
// and its app's.
import { randomBytes } from 'node:crypto';
import http from 'node:http';
import { toNodeHandler } from '@modelcontextprotocol/node';
import { createMcpHandler, type McpServer } from '@modelcontextprotocol/server';
import { BASIC_CATALOG } from '../catalog-id.js';
import type { A2uiClientMessage, Checked } from '../a2ui-check.js';
import { unsafePath, type A2uiMessage, type SurfaceState } from '../surface-stream.js';
import { MAX_HOST_PATHS, MAX_HOST_PATH_CHARS } from './limits.js';
import { listenLoopback } from './loopback.js';
import { SurfaceSession, type ReadMessages, type SentBy, type SessionHooks, type SurfaceChange } from './session.js';
import { serverFor } from './tools.js';

export {
  appHtml,
  fromApp,
  textOnly,
  withRegisteredApps,
  type AppCall,
  type AppHooks,
  type AppsProvider,
} from './apps.js';
export type { ReadMessages, SentBy, SessionHooks, SurfaceChange };
export { MAX_HOST_PATHS, MAX_QUEUED, MAX_SURFACES, MAX_WAIT_MS } from './limits.js';

/** A place the host may keep: a JSON Pointer of one or more segments, never the whole data model (/) and never a
 *  trailing /. */
const HOST_PATH = /^(\/[^/]+)+$/;

export type UiOptions = {
  /** The A2UI catalogs the window draws, by id: A2UI's basic catalog unless the host registers others. */
  catalogIds?: readonly string[];
  /** The catalogs' definitions, for an agent that reads them (A2UI's client capabilities, inlineCatalogs). */
  inlineCatalogs?: readonly Record<string, unknown>[];
  /** Where a session's token goes: the URL's path (the default), or an Authorization header on the bare /mcp URL. */
  mcpTokenIn?: 'path' | 'header';
  /** The data model's places the host fills itself (JSON Pointers, such as '/results'): the agent's surfaces may bind to
   *  them and read them, and the agent may not write them (UiSession.send may). */
  hostPaths?: readonly string[];
};
/** How the host sends: notify false leaves onSurface untold, for surfaces the window already has (a restore). */
export type HostSendOptions = { notify?: boolean };
/** How the agent's runtime reaches a session: an MCP server over HTTP, with its headers. */
export type UiEndpoint = { name: 'ui'; transport: 'http'; url: string; headers: Record<string, string> };
export type UiSessionOptions = SessionHooks;
export type UiSession = {
  /** The endpoint to give the agent's runtime. */
  readonly mcpServer: UiEndpoint;
  /** The surfaces as they are now. */
  surfaces(): SurfaceState[];
  /** The messages that make every surface from nothing: for a window that opens late, or lost what it held. */
  snapshot(): A2uiMessage[];
  /** The host's own A2UI messages (surfaces it restores, data it fills), checked as the agent's are and applied all or
   *  none, places it keeps included: the surfaces there are after them, or why not. Changes say they are the host's. */
  send(messages: unknown, options?: HostSendOptions): Checked<string[]>;
  /** A message the window sends back (an action, an error), for the agent: undefined when kept, else why not. */
  deliver(message: unknown): string | undefined;
  /** The window's messages the agent has not read, as a2ui_read gives them, for a host that reads them itself. */
  read(waitMs?: number): Promise<ReadMessages>;
  /** Revoke the endpoint and stop. */
  close(): void;
};
export type Ui = {
  open(options?: UiSessionOptions): UiSession;
  /** The MCP endpoint's port, on loopback. */
  readonly port: number;
  close(): Promise<void>;
};
export type { A2uiClientMessage };

/** Start the provider: open a session for each agent that drives a window. */
export async function startUi(options: UiOptions = {}): Promise<Ui> {
  const catalogIds = [...(options.catalogIds ?? [BASIC_CATALOG])];
  const hostPaths = [...(options.hostPaths ?? [])];
  if (
    hostPaths.length > MAX_HOST_PATHS ||
    hostPaths.some(
      (p) => typeof p !== 'string' || p.length > MAX_HOST_PATH_CHARS || !HOST_PATH.test(p) || unsafePath(p),
    )
  )
    throw new Error(
      `startUi: hostPaths names at most ${MAX_HOST_PATHS} places of the data model, each a JSON Pointer such as /results, never / itself, nor through __proto__, constructor or prototype`,
    );
  if (!catalogIds.length || catalogIds.some((id) => typeof id !== 'string' || !id))
    throw new Error('startUi: catalogIds names the catalogs the window draws, by id');
  const capabilities = () => ({
    'v0.9': {
      supportedCatalogIds: catalogIds,
      ...(options.inlineCatalogs ? { inlineCatalogs: structuredClone(options.inlineCatalogs) } : {}),
    },
  });
  const endpoints = new Map<string, () => McpServer>();
  const handler = createMcpHandler(({ requestInfo }) => {
    const createServer = endpoints.get(new URL(requestInfo?.url ?? 'http://x/').pathname.split('/')[2] ?? '');
    if (!createServer) throw new Error('unknown session');
    return createServer();
  });
  const node = toNodeHandler(handler);
  const mcp = http.createServer((req, res) => {
    const host = req.headers.host;
    if (host !== `127.0.0.1:${port}` && host !== `localhost:${port}`) {
      res.writeHead(403).end();
      return;
    }
    if (req.headers.origin !== undefined && req.headers.origin !== `http://${host}`) {
      res.writeHead(403).end();
      return;
    }
    const target = req.url ?? '';
    if (!target.startsWith('/') || target.startsWith('//') || /[\\#]/.test(target)) {
      res.writeHead(400).end();
      return;
    }
    const inPath = /^\/mcp\/([a-f0-9]{32})(?:\?[^#]*)?$/.exec(target)?.[1];
    const bare = /^\/mcp(\?[^#]*)?$/.exec(target);
    const token =
      inPath ?? (bare ? /^Bearer ([a-f0-9]{32})$/.exec(String(req.headers.authorization ?? ''))?.[1] : undefined);
    if (!token || !endpoints.has(token)) {
      res.writeHead(404).end();
      return;
    }
    if (!inPath) req.url = `/mcp/${token}${bare?.[1] ?? ''}`; // the handler reads its session from the path
    node(req, res).catch(() => {
      if (!res.headersSent) res.writeHead(500).end();
      else res.destroy();
    }); // a request that fails is that request's, never the process's
  });
  const port = await listenLoopback(mcp).catch(async (error: unknown) => {
    await handler.close();
    throw error;
  });

  const sessions = new Set<UiSession>();
  let closing: Promise<void> | undefined;
  return {
    port,
    open(hooks = {}) {
      if (closing) throw new Error('The UI provider has closed.');
      const token = randomBytes(16).toString('hex');
      const state = new SurfaceSession(catalogIds, hooks, hostPaths);
      endpoints.set(token, () => serverFor(state, capabilities, hostPaths));
      const url = `http://127.0.0.1:${port}/mcp/${token}`;
      const mcpServer: UiEndpoint =
        options.mcpTokenIn === 'header'
          ? {
              name: 'ui',
              transport: 'http',
              url: `http://127.0.0.1:${port}/mcp`,
              headers: { Authorization: `Bearer ${token}` },
            }
          : { name: 'ui', transport: 'http', url, headers: {} };
      const session: UiSession = {
        mcpServer,
        surfaces: () => state.states(),
        snapshot: () => state.snapshot(),
        send: (messages, sent = {}) => state.send(messages, 'host', sent.notify ?? true),
        deliver: (message) => state.deliver(message),
        read: (waitMs) => state.read(waitMs),
        close() {
          if (!sessions.delete(session)) return;
          endpoints.delete(token); // revoked before anything else, so no request reaches what is closing
          state.close();
        },
      };
      sessions.add(session);
      return session;
    },
    close() {
      // Set the promise first so that nothing opens a session, or starts a second shutdown, while this one runs.
      return (closing ??= (async () => {
        const errors: unknown[] = [];
        for (const session of sessions) {
          try {
            session.close();
          } catch (error) {
            errors.push(error);
          }
        }
        try {
          await handler.close();
          const closed = new Promise<void>((resolve) => mcp.close(() => resolve()));
          mcp.closeAllConnections(); // a client kept alive, or waiting on a call, does not hold the close
          await closed;
        } catch (error) {
          errors.push(error);
        }
        if (errors.length) throw new AggregateError(errors, 'Failed to clean up the UI provider resources');
      })());
    },
  };
}

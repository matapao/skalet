// An app's own connections, when its manifest asks for them (connections): instances of connectors the app adds and
// keeps, as many of one as it wants, each shown as the app likes. Only the app and Skalet use them, and only the app and
// the owner change them. The owner's word is a floor: an app's rule for a tool only tightens the owner's, and a
// connection the owner turned off stays off until they turn it on.
import { hostFetch, refusal } from './host.ts';

type Rule = 'on' | 'ask' | 'off';
/** A connection as Skalet keeps it: its connector's definition, its tools, and where it stands. */
export interface Connection {
  id: string;
  kind: 'http' | 'sse' | 'rest' | 'api';
  url: string;
  /** An api connector's description. */
  api?: Record<string, unknown>;
  /** Each tool with gatewayName, the name a turn grants it by (runSession's tools). */
  tools: { name: string; gatewayName: string; description: string; inputSchema: Record<string, unknown>; [key: string]: unknown }[];
  enabled: boolean;
  revision: string;
  /** It holds a sign-in's token, or a bearer token given it (hasBearer). */
  hasSignIn: boolean;
  hasBearer?: boolean;
  /** A sign-in in the browser waits for its provider, and why the last one ended without a token. */
  signingIn?: boolean;
  signInError?: string;
  /** The owner's rule for each tool that isn't on, and the app's own; appDefault is the app's for every tool it named
   *  none for, those its server adds later too (on when absent). A call meets the stricter. */
  rules?: Record<string, Rule>;
  appRules?: Record<string, Rule>;
  appDefault?: Rule;
  app: string;
  /** The owner turned it off: only they turn it on. */
  ownerOff?: boolean;
  /** An api connector's inputs given a value, and the values of those that aren't secret. */
  filled?: string[];
  values?: Record<string, string>;
  /** An MCP server that asks for a sign-in: the redirect address a client of the app's own there is given. */
  signIn?: { clientId?: string; hasSecret?: boolean; redirectHost: string; redirect?: string };
  [key: string]: unknown;
}
/** An MCP server or JSON endpoint at a fixed address, or a REST API by its description. Its id is the app's to choose,
 *  and no other connection's. */
type Added =
  | { id: string; kind: 'http' | 'sse' | 'rest'; url: string; bearer?: string }
  | { id: string; kind: 'api'; api: Record<string, unknown> };

interface AppConnections {
  list(signal?: AbortSignal): Promise<Connection[]>;
  /** Adds one, or updates the app's own of the same id. It starts off. */
  add(connection: Added, signal?: AbortSignal): Promise<Connection>;
  change(id: string, revision: string, action: 'enable' | 'disable' | 'sign-out' | 'remove', signal?: AbortSignal): Promise<void>;
  /** An api connector's inputs; a secret one is never shown again. */
  inputs(id: string, revision: string, values: Record<string, string>, signal?: AbortSignal): Promise<Connection>;
  /** The provider's page to sign in at: the page opens it, and the sign-in ends in that tab (signedIn says when). */
  signIn(id: string, revision: string, signal?: AbortSignal): Promise<string>;
  /** The app's own client at an MCP connection's provider; its secret is never shown again. */
  client(
    id: string,
    revision: string,
    client: { clientId: string; clientSecret?: string; redirectHost?: '127.0.0.1' | 'localhost' },
    signal?: AbortSignal,
  ): Promise<Connection>;
  /** The app's rules for tools it names, and its default for the rest; each only tightens the owner's. A tool not
   *  named keeps its rule, and a rule equal to the default is the default's. */
  rules(id: string, revision: string, change: { rules?: Record<string, Rule>; default?: Rule }, signal?: AbortSignal): Promise<void>;
  /** The app's rule for one tool. */
  rule(id: string, revision: string, tool: string, rule: Rule, signal?: AbortSignal): Promise<void>;
  /** An api connection's new description at the same address: inputs that still fit keep their values, the sign-in
   *  stays while it is described alike, and rules stay for the tools it still has. */
  update(id: string, revision: string, api: Record<string, unknown>, signal?: AbortSignal): Promise<Connection>;
  /** A new bearer token for an MCP server or JSON endpoint that calls with one, which its server must take; it is
   *  never shown again. */
  bearer(id: string, revision: string, bearer: string, signal?: AbortSignal): Promise<Connection>;
  /** The connection once the sign-in begun with signIn ends with its token, looking every `every` ms (2 s); it throws
   *  with why when the sign-in ends without one (signInError), and when the connection is gone. */
  signedIn(id: string, options?: { signal?: AbortSignal; every?: number }): Promise<Connection>;
}

export function connectionClient(url: string): AppConnections {
  async function send(path: string, body: unknown, signal?: AbortSignal): Promise<Response> {
    const response = await hostFetch(url + path, {
      method: 'POST',
      cache: 'no-store',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify(body),
      ...(signal ? { signal } : {}),
    });
    if (!response.ok)
      throw Object.assign(new Error(await refusal(response, 'Skalet could not change the connection.')), { status: response.status });
    return response;
  }
  const at = (id: string, path = '') => '/' + encodeURIComponent(id) + path;
  const list = async (signal?: AbortSignal) => {
    const response = await hostFetch(url, { cache: 'no-store', ...(signal ? { signal } : {}) });
    if (!response.ok) throw new Error(await refusal(response, 'Skalet could not list this app’s connections.'));
    return ((await response.json()) as { connections: Connection[] }).connections;
  };
  return {
    list,
    add: async (connection, signal) => (await (await send('', connection, signal)).json()) as Connection,
    change: async (id, revision, action, signal) => void (await send(at(id), { revision, action }, signal)),
    inputs: async (id, revision, values, signal) =>
      (await (await send(at(id, '/inputs'), { revision, values }, signal)).json()) as Connection,
    signIn: async (id, revision, signal) =>
      ((await (await send(at(id, '/sign-in'), { revision }, signal)).json()) as { url: string }).url,
    client: async (id, revision, client, signal) =>
      (await (await send(at(id, '/client'), { revision, redirectHost: '127.0.0.1', ...client }, signal)).json()) as Connection,
    rules: async (id, revision, change, signal) => void (await send(at(id, '/rules'), { revision, ...change }, signal)),
    rule: async (id, revision, tool, rule, signal) => void (await send(at(id, '/rules'), { revision, rules: { [tool]: rule } }, signal)),
    update: async (id, revision, api, signal) => (await (await send(at(id, '/update'), { revision, api }, signal)).json()) as Connection,
    bearer: async (id, revision, bearer, signal) =>
      (await (await send(at(id, '/bearer'), { revision, bearer }, signal)).json()) as Connection,
    async signedIn(id, options = {}) {
      for (;;) {
        options.signal?.throwIfAborted();
        const connection = (await list(options.signal)).find((c) => c.id === id);
        if (!connection) throw new Error('This app has no connection ' + id + '.');
        if (!connection.signingIn) {
          if (connection.hasSignIn && !connection.signInError) return connection;
          throw new Error(connection.signInError ?? 'The sign-in ended without a token: begin it again.');
        }
        options.signal?.throwIfAborted();
        await new Promise<void>((resolve, reject) => {
          const timer = setTimeout(resolve, options.every ?? 2000);
          options.signal?.addEventListener('abort', () => (clearTimeout(timer), reject(options.signal?.reason)), { once: true });
        });
      }
    },
  };
}

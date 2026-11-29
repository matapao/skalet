// MCP Apps, the host's side: what a connector's app asks of its host, answered as the protocol asks, over the host's
// own connection to the connector (AppsProvider: core's gateway, or the host's own client). The window's display
// bridge (renderer/mcp-app-bridge.ts) answers what is the display's; the rest comes here:
//   ui/notifications/initialized → the call's input and its exact result, as ui/notifications/tool-input and -result
//   tools/call                   → a tool the connector lists for the app, asked of the person first (the host's ask)
//   ui/update-model-context      → passed to the host as text and structured content (no images: no pixels to a model)
//   ui/message, ui/open-link     → only through the host's own hooks, which put them before the person
//   resources/read               → the app's own connector's ui:// resources only
// An app the app registered with skalet/ui for a connector (connector-ui.ts) is read from the registry, and answered
// as the connector's own app is: withRegisteredApps.
import { appResourceMeta, forApp, MCP_APP_MIME, type AppResourceMeta } from '../mcp-apps.js';
import type { RegisteredMcpApp, UiRegistry } from '../connector-ui.js';

/** A resource's contents, as MCP's resources/read gives them. */
type Contents = { uri: string; mimeType?: string; text?: string; blob?: string; _meta?: unknown };
/** What a host gives skalet/ui to host apps: each connector, reached on the host's own connection. */
export type AppsProvider = {
  /** What the connector lists now, each tool with its _meta. */
  tools(connector: string): unknown[] | undefined;
  read(connector: string, uri: string): Promise<{ contents?: Contents[] }>;
  /** A CallToolResult. */
  call(connector: string, tool: string, args: unknown): Promise<unknown>;
};
/** The call whose app is shown: its connector and tool, the app's ui:// address, and the call's arguments and exact
 *  result (a CallToolResult). */
export type AppCall = { connector: string; tool: string; uri: string; arguments: unknown; result: unknown };
export type AppHooks = {
  /** The person's yes or no, asked in the host's own window. */
  ask(title: string, message: string): Promise<boolean>;
  /** Back to the app's frame (the bridge's send, with its frame and mount). */
  send(message: Record<string, unknown>): void;
  /** A tool the app called, once it was called. */
  onCalled?: (call: { connector: string; tool: string; arguments: unknown; result: unknown }) => void;
  /** What the app reported for the model's context: its words, its structured content, and how many blocks of other
   *  kinds (images, audio, files) were left out. */
  onModelContext?: (context: { text: string; structuredContent?: Record<string, unknown>; leftOut: number }) => void;
  /** A message the app wants sent: the person decides. */
  onMessage?: (text: string) => Promise<void> | void;
  /** A link the app wants opened: the person decides. */
  onOpenLink?: (url: string) => Promise<void> | void;
};

/** The app's HTML from its resource (text, or base64 in blob), its MIME type, and what it says of itself. */
export async function appHtml(
  p: AppsProvider,
  connector: string,
  uri: string,
): Promise<{ html: string; mimeType?: string; meta: AppResourceMeta }> {
  const r = await p.read(connector, uri);
  const c = r.contents?.find((x) => x.uri === uri) ?? r.contents?.[0];
  if (!c) throw new Error(`${connector} has no resource ${uri}`);
  const html = c.text ?? (c.blob ? Buffer.from(c.blob, 'base64').toString('utf8') : '');
  return { html, ...(c.mimeType ? { mimeType: c.mimeType } : {}), meta: appResourceMeta(c._meta) };
}

/** A provider that reads the MCP Apps registered with skalet/ui at their own ui:// addresses, each for its connector,
 *  and everything else from the host's own. */
export function withRegisteredApps(p: AppsProvider, registry: UiRegistry): AppsProvider {
  const registered = (connector: string, uri: string) =>
    registry.forConnector(connector).find((ui): ui is RegisteredMcpApp => ui.kind === 'mcp-app' && ui.uri === uri);
  return {
    tools: (connector) => p.tools(connector),
    call: (connector, tool, args) => p.call(connector, tool, args),
    async read(connector, uri) {
      const ui = registered(connector, uri);
      if (!ui) return p.read(connector, uri);
      const text = await ui.html();
      return {
        contents: [{ uri, mimeType: MCP_APP_MIME, text, ...(ui.csp ? { _meta: { ui: { csp: ui.csp } } } : {}) }],
      };
    },
  };
}

/** Only what words say: images, audio and embedded files an app reports never reach the model. */
export function textOnly(blocks: unknown): { text: string; dropped: number } {
  const xs = Array.isArray(blocks) ? (blocks as { type?: string; text?: string }[]) : [];
  return {
    text: xs
      .filter((b) => b.type === 'text' && typeof b.text === 'string')
      .map((b) => b.text!)
      .join('\n')
      .slice(0, 4000),
    dropped: xs.filter((b) => b.type !== 'text').length,
  };
}

const asText = (v: unknown) => (typeof v === 'string' ? v : '');
const record = (v: unknown) =>
  v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : undefined;

/** One message from an app's frame, answered as the protocol asks. */
export async function fromApp(
  app: AppCall,
  msg: Record<string, unknown>,
  p: AppsProvider | undefined,
  h: AppHooks,
): Promise<void> {
  const id = msg.id;
  const method = asText(msg.method);
  const reply = (result: unknown) => {
    if (id !== undefined) h.send({ jsonrpc: '2.0', id, result });
  };
  const fail = (code: number, message: string) => {
    if (id !== undefined) h.send({ jsonrpc: '2.0', id, error: { code, message } });
  };
  const params = record(msg.params) ?? {};
  switch (method) {
    case 'ui/initialize':
      return; // the window answered it: it knows the theme, the size and the locale
    case 'ui/notifications/initialized':
      h.send({ jsonrpc: '2.0', method: 'ui/notifications/tool-input', params: { arguments: app.arguments ?? {} } });
      h.send({ jsonrpc: '2.0', method: 'ui/notifications/tool-result', params: app.result ?? { content: [] } });
      return;
    case 'ping':
      return reply({});
    case 'ui/request-display-mode':
      return reply({ mode: 'inline' });
    case 'tools/call': {
      const name = asText(params.name);
      const args = params.arguments ?? {};
      if (!p) return fail(-32603, 'this host reaches no connectors for apps');
      if (!forApp(p.tools(app.connector), name)) return fail(-32602, `${name} is not a tool the app may call`);
      const yes = await h.ask(`The ${app.connector} app wants to run ${name}`, `with ${JSON.stringify(args)}`);
      if (!yes) return fail(-32001, 'the person said no');
      if (!forApp(p.tools(app.connector), name)) return fail(-32602, `${name} is no longer available to the app`);
      try {
        const result = await p.call(app.connector, name, args);
        h.onCalled?.({ connector: app.connector, tool: name, arguments: args, result });
        return reply(result);
      } catch (err) {
        return fail(-32603, (err as Error).message);
      }
    }
    case 'ui/update-model-context': {
      const t = textOnly(params.content);
      const structured = record(params.structuredContent);
      h.onModelContext?.({
        text: t.text,
        ...(structured ? { structuredContent: structured } : {}),
        leftOut: t.dropped,
      });
      return reply({});
    }
    case 'ui/message': {
      if (!h.onMessage) return fail(-32601, 'this host takes no messages from apps');
      await h.onMessage(textOnly(params.content).text);
      return reply({});
    }
    case 'ui/open-link': {
      const url = asText(params.url);
      if (!h.onOpenLink || !/^https?:\/\//.test(url)) return fail(-32601, 'this host opens no links for apps');
      await h.onOpenLink(url);
      return reply({});
    }
    case 'resources/read': {
      const uri = asText(params.uri);
      if (!p || !uri.startsWith('ui://')) return fail(-32602, 'an app reads its own ui:// resources only');
      try {
        return reply(await p.read(app.connector, uri));
      } catch (err) {
        return fail(-32603, (err as Error).message);
      }
    }
    default:
      if (id !== undefined && method) return fail(-32601, `no method ${method}`);
  }
}

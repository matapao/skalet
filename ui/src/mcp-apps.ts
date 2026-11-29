// MCP Apps (the ext-apps spec, 2026-01-26), as a host reads them: a tool's app (its ui:// resource, in
// _meta.ui.resourceUri or the older flat _meta["ui/resourceUri"]), who may call the tool (the model, the app, or both),
// and what the app's resource declares of itself in its own _meta.ui (the domains it reaches, the device permissions it
// asks for). Read here in plain code, so a host carries no app runtime of its own and the browser no SDK. Shared by the
// server and the renderer, so nothing else here.

/** The MIME type of an app's HTML resource. */
export const MCP_APP_MIME = 'text/html;profile=mcp-app';

/** Who a tool is for: the model, the app, or both (the default). */
export type McpUiToolVisibility = 'model' | 'app';
/** A tool as a server lists it: its name and its _meta, where MCP Apps says what it says. */
export type ListedTool = { name: string; _meta?: { [key: string]: unknown } };
/** The domains an app's resource declares (its _meta.ui.csp), for what each is for. */
export type AppCsp = {
  connectDomains?: string[];
  resourceDomains?: string[];
  frameDomains?: string[];
  baseUriDomains?: string[];
};
/** The device permissions an app's resource asks for (its _meta.ui.permissions), each an empty object when asked. */
export type AppPermissions = { camera?: object; microphone?: object; geolocation?: object; clipboardWrite?: object };
/** What an app's resource says of itself: its domains, the permissions it asks for, its own domain, and its border. */
export type AppResourceMeta = { csp?: AppCsp; permissions?: AppPermissions; domain?: string; prefersBorder?: boolean };

const RESOURCE_URI_META_KEY = 'ui/resourceUri';
const isRecord = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);

/** A tool's app: a ui:// resource, or nothing (an address that is not ui:// is no app's). */
export function toolResourceUri(tool: ListedTool): string | undefined {
  const ui = tool._meta?.ui as { resourceUri?: unknown } | undefined;
  const uri = ui?.resourceUri !== undefined ? ui.resourceUri : tool._meta?.[RESOURCE_URI_META_KEY];
  return typeof uri === 'string' && uri.startsWith('ui://') ? uri : undefined;
}

/** A tool's ui metadata, as the spec's schema reads it: an object whose visibility, if said, lists model and/or app. */
const visibilityOf = (ui: unknown): { ok: false } | { ok: true; visibility?: McpUiToolVisibility[] } => {
  if (!isRecord(ui)) return { ok: false };
  const said = ui.visibility;
  if (said === undefined) return { ok: true };
  return Array.isArray(said) && said.every((v) => v === 'model' || v === 'app')
    ? { ok: true, visibility: said as McpUiToolVisibility[] }
    : { ok: false };
};

const findTool = (tools: unknown[] | undefined, name: string) =>
  (tools as ListedTool[] | undefined)?.find((tool) => tool?.name === name);

/** The app of the tool of that name among those a server listed. */
export function resourceOf(tools: unknown[] | undefined, name: string): string | undefined {
  const tool = findTool(tools, name);
  return tool && toolResourceUri(tool);
}

/** Both audiences are allowed by default. A malformed or empty visibility declaration grants neither. */
export function toolVisibleTo(tool: ListedTool, audience: McpUiToolVisibility): boolean {
  const meta = tool._meta;
  if (meta === undefined) return true;
  if (!isRecord(meta)) return false;
  if (meta.ui === undefined) return true;
  const read = visibilityOf(meta.ui);
  return read.ok && (read.visibility?.includes(audience) ?? true);
}

/** Whether an app may call the tool of that name: one its server lists now, for the app. */
export function forApp(tools: unknown[] | undefined, name: string): boolean {
  const tool = findTool(tools, name);
  return !!tool && toolVisibleTo(tool, 'app');
}

/** A host submit is tied to the tool whose resource is mounted here. Recheck current discovery on every call. */
export function canSubmitApp(tools: unknown[] | undefined, tool: string, uri: string): boolean {
  return resourceOf(tools, tool) === uri && !!uri && forApp(tools, tool);
}

const strings = (v: unknown): string[] | undefined =>
  Array.isArray(v) && v.every((x): x is string => typeof x === 'string') ? v : undefined;
const asked = (v: unknown) => (isRecord(v) ? {} : undefined);

/** What an app's resource content says of itself in its _meta.ui, as the spec reads it; anything else left out. */
export function appResourceMeta(meta: unknown): AppResourceMeta {
  const ui = isRecord(meta) ? meta.ui : undefined;
  if (!isRecord(ui)) return {};
  const out: AppResourceMeta = {};
  if (isRecord(ui.csp)) {
    const csp: AppCsp = {};
    for (const key of ['connectDomains', 'resourceDomains', 'frameDomains', 'baseUriDomains'] as const) {
      const list = strings(ui.csp[key]);
      if (list) csp[key] = list;
    }
    out.csp = csp;
  }
  if (isRecord(ui.permissions)) {
    const permissions: AppPermissions = {};
    for (const key of ['camera', 'microphone', 'geolocation', 'clipboardWrite'] as const) {
      const said = asked(ui.permissions[key]);
      if (said) permissions[key] = said;
    }
    out.permissions = permissions;
  }
  if (typeof ui.domain === 'string') out.domain = ui.domain;
  if (typeof ui.prefersBorder === 'boolean') out.prefersBorder = ui.prefersBorder;
  return out;
}

/** A domain an app declares, as a CSP source: https, a host of two labels or more (a leading "*." for its subdomains,
 *  never "*" alone, "*.com" or a wildcard elsewhere), and a port if it names one. */
const DOMAIN =
  /^https:\/\/(?:\*\.)?[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+(?::\d{1,5})?$/i;
const origins = (xs?: string[]) =>
  (xs ?? [])
    .filter(
      (d) =>
        typeof d === 'string' &&
        DOMAIN.test(d) &&
        (!d.startsWith('https://*.') || d.slice(10).split(':')[0].includes('.')),
    )
    .join(' ');

/** The Content-Security-Policy a host serves an app's document with: no fetch from the network at all, or, where the
 *  host lets the app reach it (network), the domains it declared (https only), each for what it declared it for;
 *  scripts from its own document, blob: and those domains, never data:. Who may frame it is the host's to add. */
export function appCsp(c: AppCsp = {}, network = false): string {
  const declared = (xs?: string[]) => (network ? origins(xs) : '');
  const resources = declared(c.resourceDomains),
    connects = declared(c.connectDomains),
    frames = declared(c.frameDomains),
    bases = declared(c.baseUriDomains);
  return [
    `default-src 'none'`,
    `script-src 'unsafe-inline' 'unsafe-eval' blob: ${resources}`,
    `style-src 'unsafe-inline' data: ${resources}`,
    `img-src data: blob: ${resources}`,
    `font-src data: ${resources}`,
    `media-src data: blob: ${resources}`,
    `connect-src ${connects || "'none'"}`,
    `frame-src ${frames || "'none'"}`,
    `object-src 'none'`,
    `base-uri ${bases || "'none'"}`,
    `form-action 'none'`,
  ]
    .map((x) => x.trim())
    .join('; ');
}

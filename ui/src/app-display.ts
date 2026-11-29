// What the display answers of an MCP App itself, as MCP Apps' AppBridge answers it (ext-apps 2026-01-26): its
// initialization (the host's info, capabilities and context, in the protocol the app asked for, or the current one), a
// ping, the display mode it asks for (inline is the only one here), the size it reports, and what has changed in its
// host context since it was told. No DOM: the window's bridge (renderer/mcp-app-bridge.ts) takes these answers to the
// app's frame. Shared by the server and the renderer, so nothing else here.
import {
  APPS_PROTOCOL,
  LEGACY_APPS_PROTOCOL,
  isDisplayMode,
  isInitializeParams,
  type AppRpc,
  type InitializeParams,
} from './app-rpc.js';

export const INITIALIZE = 'ui/initialize';
const INITIALIZED = 'ui/notifications/initialized';
const SIZE_CHANGED = 'ui/notifications/size-changed';
const PING = 'ping';
const DISPLAY_MODE = 'ui/request-display-mode';
export const HOST_CONTEXT_CHANGED = 'ui/notifications/host-context-changed';
export const TEARDOWN = 'ui/resource-teardown';
/** The requests the display answers alone: they never reach the host. */
export const LOCAL_REQUESTS: ReadonlySet<string> = new Set([PING, DISPLAY_MODE]);
/** What the display reads before it carries a message on: an app's initialization, its size, and its local requests. */
export const DISPLAY_METHODS: ReadonlySet<string> = new Set([INITIALIZE, INITIALIZED, SIZE_CHANGED, ...LOCAL_REQUESTS]);
/** The tallest an app's frame is drawn, in CSS pixels: what its host context says, and the most its size-changed sets. */
export const MAX_HEIGHT = 2000;
/** The shortest an app's frame is drawn, in CSS pixels, whatever size it reports: enough to see it is there. */
export const MIN_HEIGHT = 80;

export const HOST_INFO = { name: '@skalet/ui', version: '0.3.0' };
export const HOST_CAPABILITIES = {
  serverTools: {},
  serverResources: {},
  logging: {},
  updateModelContext: { text: {} },
  message: { text: {} },
  openLinks: {},
};

/** What an app is told of its host, as MCP Apps' McpUiHostContext has it. */
export type HostContext = {
  styles?: { variables: Record<string, string> };
  theme: 'light' | 'dark';
  displayMode: 'inline';
  availableDisplayModes: ['inline'];
  containerDimensions: { width: number; maxHeight: number };
  locale?: string;
  timeZone: string;
  platform: 'desktop';
};
/** What can change of a host context while an app runs. */
export type HostNow = { theme: 'light' | 'dark'; locale?: string; width: number };

/** The window's language as an app hears it: a BCP 47 tag, in its canonical form; undefined for none, or for what is
 *  not a tag. */
export function localeOf(tag: unknown): string | undefined {
  if (typeof tag !== 'string' || !tag) return undefined;
  try {
    return Intl.getCanonicalLocales(tag)[0];
  } catch {
    return undefined;
  }
}

/** A host context: the host's style variables (when it has any), and the theme, language and width now. */
export function hostContextOf(now: HostNow, styles: Record<string, string>, timeZone: string): HostContext {
  return {
    ...(Object.keys(styles).length ? { styles: { variables: { ...styles } } } : {}),
    theme: now.theme,
    displayMode: 'inline',
    availableDisplayModes: ['inline'],
    containerDimensions: { width: now.width, maxHeight: MAX_HEIGHT },
    ...(now.locale ? { locale: now.locale } : {}),
    timeZone,
    platform: 'desktop',
  };
}

/** What has changed since the app was told: those fields alone, or undefined for nothing. A frame out of sight has no
 *  width to tell (0); it tells its width again once it is back. */
export function contextChanges(told: HostContext, now: HostNow): Partial<HostContext> | undefined {
  const changed: Partial<HostContext> = {};
  if (now.theme !== told.theme) changed.theme = now.theme;
  if (now.locale !== told.locale && now.locale !== undefined) changed.locale = now.locale;
  if (now.width > 0 && now.width !== told.containerDimensions.width)
    changed.containerDimensions = { width: now.width, maxHeight: MAX_HEIGHT };
  return Object.keys(changed).length ? changed : undefined;
}

/** An app's initialization, with what early apps leave out (those that ask for the host context alone) filled in as
 *  the protocol's defaults: the params to check, or undefined when they are not the protocol's. */
export function initializeParams(params: Record<string, unknown> | undefined): InitializeParams | undefined {
  const filled = {
    protocolVersion: APPS_PROTOCOL,
    appInfo: { name: 'app', version: 'unknown' },
    appCapabilities: {},
    ...params,
  };
  return isInitializeParams(filled) ? filled : undefined;
}

/** The protocol an app is answered in: the older one, for an app that asked for it, else the current one. */
export const protocolFor = (requested: string) =>
  requested === LEGACY_APPS_PROTOCOL ? LEGACY_APPS_PROTOCOL : APPS_PROTOCOL;

/** What the display does with one of an app's display messages: answer it (result or error), set its frame's height,
 *  or nothing (a notification that asks nothing of the display). */
export type DisplayAnswer =
  { result: unknown } | { error: { code: number; message: string } } | { height: number } | undefined;

/** The display's answer to a display message, its host context as last told, and the protocol it speaks with the app. */
export function displayAnswer(rpc: AppRpc, told: HostContext, protocolVersion: string): DisplayAnswer {
  const params = rpc.params ?? {};
  if (rpc.id === undefined) {
    const { width, height } = params;
    const size = (v: unknown) => v === undefined || (typeof v === 'number' && Number.isFinite(v));
    if (rpc.method !== SIZE_CHANGED || !size(width) || !size(height)) return undefined;
    return typeof height === 'number' && height > 0
      ? { height: Math.min(MAX_HEIGHT, Math.max(MIN_HEIGHT, height)) }
      : undefined;
  }
  if (rpc.method === INITIALIZE)
    return { result: { protocolVersion, hostCapabilities: HOST_CAPABILITIES, hostInfo: HOST_INFO, hostContext: told } };
  if (rpc.method === PING) return { result: {} };
  if (rpc.method === DISPLAY_MODE)
    return isDisplayMode(params.mode)
      ? { result: { mode: told.displayMode } }
      : { error: { code: -32602, message: 'Invalid params for ui/request-display-mode: mode: Invalid input' } };
  return { error: { code: -32601, message: 'Method not found' } }; // a notification's method, sent as a request
}

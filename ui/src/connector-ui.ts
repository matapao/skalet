// Which UI a connector's calls show, by the app's own choice for each connector:
//   'native'           the provider's own MCP App: the ui:// resource its tool names (_meta.ui.resourceUri), read from
//                      the connector itself over the host's connection (the default);
//   { registered: id } a UI the app registered with skalet/ui for that connector: an MCP App it ships itself, served as
//                      a ui:// resource of the host's own, or an A2UI surface made from the call;
//   'off'              none.
// The choices are the app's data, kept where it keeps its settings; skalet/ui stores nothing. Shared by the server and
// the renderer, so nothing else here.
import { toolResourceUri, type AppCsp, type ListedTool } from './mcp-apps.js';
import type { A2uiMessage } from './surface-stream.js';

/** A connector's call, as a registered A2UI surface is made from it: its tool, its arguments and its result (an MCP
 *  CallToolResult). */
export type ConnectorCall = { connector: string; tool: string; arguments: unknown; result: unknown };
type Registered = {
  /** The id the app's choices name it by. */
  id: string;
  /** The connector it is for, by the name the host's connection gives it. */
  connector: string;
  /** The tools it is for; every tool of the connector when not said. */
  tools?: readonly string[];
};
/** An MCP App the app ships itself: its HTML (MCP_APP_MIME), at a ui:// address of the host's own, with the domains it
 *  declares. The host serves it as it serves a provider's own, and answers it as it answers one (server/apps.ts). */
export type RegisteredMcpApp = Registered & {
  kind: 'mcp-app';
  uri: string;
  html: () => string | Promise<string>;
  csp?: AppCsp;
};
/** An A2UI surface: the catalogs its components come from, and the A2UI messages it is made of for a call. */
export type RegisteredA2ui = Registered & {
  kind: 'a2ui';
  catalogIds: readonly string[];
  surface: (call: ConnectorCall) => A2uiMessage[];
};
export type RegisteredUi = RegisteredMcpApp | RegisteredA2ui;

/** Which UI a connector's calls show. */
export type UiChoice = 'native' | 'off' | { registered: string };
/** The app's choices, by connector: a connector it names no choice for shows its provider's own MCP App. */
export type UiChoices = Readonly<Record<string, UiChoice>>;
/** The UI a call shows: its provider's own app, or one registered with skalet/ui; undefined for none. */
export type UiForCall = { source: 'native'; uri: string } | { source: 'registered'; ui: RegisteredUi } | undefined;

export type UiRegistry = {
  /** The registered UI of that id. */
  get(id: string): RegisteredUi | undefined;
  /** The UIs registered for a connector, in the order they were registered. */
  forConnector(connector: string): RegisteredUi[];
  readonly size: number;
};

const nonEmpty = (v: unknown): v is string => typeof v === 'string' && v.length > 0;

/** The registry of the UIs an app ships for its connectors. Refuses an id given twice, a UI without its id or
 *  connector, an MCP App whose address is not ui://, and an A2UI surface without its catalogs. */
export function uiRegistry(uis: readonly RegisteredUi[]): UiRegistry {
  const byId = new Map<string, RegisteredUi>();
  for (const ui of uis) {
    if (!nonEmpty(ui.id)) throw new Error('A registered UI needs its id');
    if (!nonEmpty(ui.connector)) throw new Error(`The UI ${ui.id} needs the connector it is for`);
    if (byId.has(ui.id)) throw new Error(`The UI ${ui.id} is registered twice`);
    if (ui.tools !== undefined && !(Array.isArray(ui.tools) && ui.tools.every(nonEmpty)))
      throw new Error(`The UI ${ui.id} names its tools as a list of names`);
    if (ui.kind === 'mcp-app') {
      if (!ui.uri.startsWith('ui://')) throw new Error(`The MCP App ${ui.id} needs a ui:// address`);
      if (typeof ui.html !== 'function') throw new Error(`The MCP App ${ui.id} needs its HTML`);
    } else if (ui.kind === 'a2ui') {
      if (!ui.catalogIds.length || !ui.catalogIds.every(nonEmpty))
        throw new Error(`The A2UI surface ${ui.id} needs the catalogs it draws from`);
      if (typeof ui.surface !== 'function') throw new Error(`The A2UI surface ${ui.id} needs its surface`);
    } else throw new Error(`The UI ${String((ui as { id?: unknown }).id)} is neither an MCP App nor an A2UI surface`);
    byId.set(ui.id, ui);
  }
  return {
    get: (id) => byId.get(id),
    forConnector: (connector) => [...byId.values()].filter((ui) => ui.connector === connector),
    size: byId.size,
  };
}

/** The app's choice for a connector: its own, or 'native' when it names none. Read as an own property only. */
export function choiceFor(choices: UiChoices, connector: string): UiChoice {
  return Object.hasOwn(choices, connector) ? choices[connector] : 'native';
}

/** What is wrong with a choice for a connector, or undefined when nothing is: a choice that is none of the three, a
 *  registered id that names no UI, and a UI registered for another connector. */
export function choiceProblem(connector: string, choice: unknown, registry: UiRegistry): string | undefined {
  if (choice === 'native' || choice === 'off') return undefined;
  const id = (choice as { registered?: unknown } | null)?.registered;
  if (!choice || typeof choice !== 'object' || !nonEmpty(id) || Object.keys(choice).length !== 1)
    return `The choice for ${connector} is not 'native', 'off' or { registered: id }`;
  const ui = registry.get(id);
  if (!ui) return `No UI is registered as ${id} (the choice for ${connector})`;
  if (ui.connector !== connector) return `The UI ${id} is registered for ${ui.connector}, not ${connector}`;
  return undefined;
}

/** What is wrong with an app's choices, one line for each connector whose choice is wrong; none when all hold. */
export function choicesProblems(choices: UiChoices, registry: UiRegistry): string[] {
  return Object.keys(choices).flatMap((connector) => choiceProblem(connector, choices[connector], registry) ?? []);
}

/** The UI a connector's call shows, by the app's choice for that connector:
 *  - 'native': its tool's own MCP App (listedTool is the tool as the connector lists it now), or none if it has none;
 *  - { registered: id }: that UI, if it is for this tool, else none;
 *  - 'off': none.
 *  Throws for a choice that is wrong (choiceProblem), so a wrong setting is seen and never shows another UI. */
export function uiForCall(options: {
  connector: string;
  tool: string;
  listedTool?: ListedTool;
  choices: UiChoices;
  registry: UiRegistry;
}): UiForCall {
  const { connector, tool, listedTool, choices, registry } = options;
  const choice = choiceFor(choices, connector);
  const problem = choiceProblem(connector, choice, registry);
  if (problem) throw new Error(problem);
  if (choice === 'off') return undefined;
  if (choice === 'native') {
    const uri = listedTool && listedTool.name === tool ? toolResourceUri(listedTool) : undefined;
    return uri ? { source: 'native', uri } : undefined;
  }
  const ui = registry.get(choice.registered)!;
  return !ui.tools || ui.tools.includes(tool) ? { source: 'registered', ui } : undefined;
}

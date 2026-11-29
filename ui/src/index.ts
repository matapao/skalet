// @skalet/ui: protocol support for agents that drive an app's UI, and nothing drawn of its own. A2UI (v0.9) for
// surfaces an agent writes, MCP Apps for the apps a connector ships for its tools, and the choice, for each connector,
// of its provider's own app or one registered here. Browser-safe: the renderer is @skalet/ui/renderer, the MCP
// provider and an app's messages are @skalet/ui/server.
export { A2UI_VERSION, BASIC_CATALOG, componentsOf, dataModelOf, surfaceOf } from './catalog-id.js';
export {
  applyMessages,
  dataWrites,
  messagesOf,
  sameJson,
  stateOf,
  surfaceDelta,
  surfaceGone,
  surfaceIdOf,
  surfacesAfter,
  type A2uiMessage,
  type SurfaceState,
} from './surface-stream.js';
export { MAX_SURFACE_NODES, withinSurfaceLimits } from './surface-limits.js';
export {
  checkClientMessage,
  checkMessages,
  clientSurfaceOf,
  jsonLength,
  MAX_BATCH_CHARS,
  MAX_CLIENT_CHARS,
  type A2uiClientMessage,
  type Checked,
} from './a2ui-check.js';
export {
  appCsp,
  appResourceMeta,
  canSubmitApp,
  forApp,
  MCP_APP_MIME,
  resourceOf,
  toolResourceUri,
  toolVisibleTo,
  type AppCsp,
  type AppPermissions,
  type AppResourceMeta,
  type ListedTool,
  type McpUiToolVisibility,
} from './mcp-apps.js';
export {
  APPS_PROTOCOL,
  LEGACY_APPS_PROTOCOL,
  appRpcOf,
  isDisplayMode,
  isInitializeParams,
  isResponseTo,
  type AppRpc,
  type InitializeParams,
  type RpcId,
} from './app-rpc.js';
export {
  choiceFor,
  choiceProblem,
  choicesProblems,
  uiForCall,
  uiRegistry,
  type ConnectorCall,
  type RegisteredA2ui,
  type RegisteredMcpApp,
  type RegisteredUi,
  type UiChoice,
  type UiChoices,
  type UiForCall,
  type UiRegistry,
} from './connector-ui.js';

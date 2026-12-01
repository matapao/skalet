// skalet: what an app's service learns from the Skalet that runs it, or gives itself where it runs on its own (app.ts).
// Skalet's core comes as skalet/core, and its UI protocols (MCP, MCP Apps, A2UI) as skalet/ui, each subpath as
// @skalet/core's and @skalet/ui's own.
export {
  endWithSkalet,
  NotInSkalet,
  skaletApp,
  type Audience,
  type Listen,
  type RequestHeaders,
  type RuntimeFolder,
  type RuntimeId,
  type SkaletApp,
  type SpacesSocket,
  type Standalone,
  type StandaloneListener,
} from './app.ts';
// What an app says of itself as it runs, for the dot on its box in the launcher, as app.status() reports it.
export { StatusReporter, type AppStatus } from './status.ts';
// The models of the owner's inference endpoints each runtime may use (SKALET_INFERENCE), as app.inference() gives them.
export { readInference, type InferenceChoice, type RuntimeInference } from './inference.ts';
// The app's tools (skalet.json's tools), answered for Skalet, which offers them to agents over MCP: the app writes none.
export { appTools, ToolRefusal, type AppTools, type ToolCall, type ToolFunction } from './tools.ts';

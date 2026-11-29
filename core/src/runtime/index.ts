// The coding agents a host runs: Claude Code and Codex, each an entry of agents.ts that one runtime runs through the
// agent's own SDK, and a simulated one. The host lends its own names and words.
export { claudeAgent, codexAgent, tierModel, type Agent } from './agents.js';
export { AGENT_PROGRAMS, agentEnv, checkProgram, chosenPrograms, findProgram, type AgentProgram } from './programs.js';
export { runtimePlatform, type RuntimePlatform, type Launched } from './platform.js';
export { AgentRuntime, type RuntimeOptions } from './runtime.js';
// Where a run's model runs when not on its agent's maker's: a model of an inference endpoint, through the agent's own
// settings; and what each runtime may use, as a host gives it (Skalet's SKALET_INFERENCE and its keys' variables).
export {
  claudeInferenceEnv,
  codexInferenceSettings,
  inferenceFor,
  readInference,
  type Inference,
  type InferenceSet,
} from './inference.js';
// What a run's commands never write in its folder; a host that writes into a run's folder itself keeps to it too.
export { AGENT_SETTINGS } from './sandbox/places.js';
export { SimulatedRuntime } from './simulated.js';
// With emptyUsage and failure a host's own runtime makes its results as core's do: nothing used, a run that failed.
export {
  emptyUsage,
  failure,
  isTier,
  type AgentAsk,
  type AgentFormField,
  type AgentLogin,
  type AgentSetting,
  type AskAnswer,
  type ClaudeWords,
  type CodexWords,
  type Host,
} from './types.js';
export type {
  McpServerSpec,
  ModelTier,
  RunHandle,
  RunProgress,
  RunResult,
  RunSpec,
  Runtime,
  RuntimeHealth,
  TokenUsage,
} from './types.js';

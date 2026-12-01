// One run of Codex through the Codex SDK: its settings from the run and its settings file for this system
// (sandbox/codex.*.ts), handed to Codex on its command line; what it does as the run's progress, and how it ended.
// Codex asks no one: what would go beyond its sandbox it refuses itself.

import {
  Codex,
  type FileChangeItem,
  type ModelReasoningEffort,
  type ThreadEvent,
  type ThreadItem,
  type ThreadOptions,
  type Usage,
  type UserInput,
} from '@openai/codex-sdk';
import { runtimeLimits as L } from '../limits.js';
import { codexInferenceSettings } from './inference.js';
import { VALUES } from './programs.js';
import { shownName, shownPath, stretches, withValues } from './progress.js';
import { forThisSystem, promptOf, saysSignedOut, type Turn } from './runtime.js';
import { CODEX_FEATURES, CODEX_FEATURES_ON } from './sandbox/codex-features.js';
import { codexOnLinux } from './sandbox/codex.linux.js';
import { codexOnMacos } from './sandbox/codex.macos.js';
import { codexOnWindows } from './sandbox/codex.windows.js';
import { outside } from './sandbox/places.js';
import { emptyUsage, errorText, isTier, type ModelTier, type RunResult, type RunSpec } from './types.js';

/** Codex's settings file for each system it runs on (sandbox/). */
const CODEX_ON: Partial<Record<NodeJS.Platform, typeof codexOnMacos>> = {
  darwin: codexOnMacos,
  linux: codexOnLinux,
  win32: codexOnWindows,
};

/** The efforts it takes. */
const EFFORTS: ModelReasoningEffort[] = ['minimal', 'low', 'medium', 'high', 'xhigh', 'max'];
/** Files it is given as pictures to see, besides their links. */
const PICTURES = /^image\/(png|jpeg|gif|webp)$/i;
/** What it says when it isn't signed in itself for the host. */
const SIGN_IN_RE = /\b401\b|unauthori[sz]ed|not logged in|codex login/i;
/**
 * A model-only decision's own settings: no command, no question to the person and no sleep, and as every run, no
 * helper. Its model comes with two tools no setting takes away: its patch tool, which writes only in the run's scratch
 * there, and its clock.
 */
const MODEL_ONLY = {
  tools: { experimental_request_user_input: { enabled: false } },
  features: { ...CODEX_FEATURES, shell_tool: false, sleep_tool: false },
};
/** A command as it ran it, through its shell (`/bin/zsh -lc 'npm test'`), as it was given (`npm test`). */
const IN_SHELL = /^(?:\S*\/)?(?:ba|z)?sh -l?c (['"])([\s\S]*)\1$/;

/** A string as TOML writes it: as JSON does, with U+007F escaped too, which no TOML string holds as it is. */
const tomlString = (s: string) => JSON.stringify(s).replaceAll('\x7f', '\\u007f');

/** A value as TOML writes it inline, as Codex's `--config key=value` reads it: a JSON string is a TOML string. */
function toml(value: unknown): string {
  if (typeof value === 'string') return tomlString(value);
  if (typeof value === 'number' || typeof value === 'boolean') return String(value);
  if (Array.isArray(value)) return `[${value.map(toml).join(', ')}]`;
  if (typeof value === 'object' && value !== null) {
    const key = (k: string) => (/^[A-Za-z0-9_-]+$/.test(k) ? k : tomlString(k));
    const entries = Object.entries(value).map(([k, v]) => `${key(k)} = ${toml(v)}`);
    return entries.length ? `{ ${entries.join(', ')} }` : '{}';
  }
  throw new Error(`Codex can't be given ${String(value)} as a setting`);
}

/** Settings as Codex's `--config` takes them: one `key=value` each, the value as TOML. */
const overrides = (settings: Record<string, unknown>) =>
  Object.entries(settings).map(([key, value]) => `${key}=${toml(value)}`);

/**
 * Its settings for the run as Codex takes them on its command line, one whole table per key: a key's dots are its own
 * there, so a table keyed by paths goes inline. The connectors' values aren't among them: they are in `values`, the
 * variables Codex reads them from, which its commands never get.
 */
function settingsFor(t: Turn): { settings: string[]; values: Record<string, string> } {
  const { spec } = t;
  const own = forThisSystem(CODEX_ON, 'Codex')(t.places, spec.purpose === 'work' ? 'work' : 'read');
  const values: Record<string, string> = {};
  const valueOf = (value: string) => {
    const name = `${VALUES}${Object.keys(values).length}`;
    values[name] = value;
    return name;
  };
  // On an inference endpoint's model, Codex's own provider settings for it (inference.ts), its key in a variable of
  // the run's values, as a connector's are.
  const { inference } = t;
  const local = inference ? codexInferenceSettings(inference, inference.key ? valueOf(inference.key) : undefined) : {};
  // A model-only decision gets no MCP server, not even the run's own.
  if (spec.purpose === 'inference') return { settings: overrides({ ...own, ...MODEL_ONLY, ...local }), values };
  // The host's servers at their addresses. They gate each call themselves: Codex doesn't ask about them again. A call to
  // them may wait for the person as long as the core lets it (limits.ts).
  const servers = Object.fromEntries(
    spec.mcpServers.map((s) => [
      s.name,
      {
        url: s.url,
        env_http_headers: Object.fromEntries(Object.entries(s.headers).map(([name, value]) => [name, valueOf(value)])),
        default_tools_approval_mode: 'approve',
        tool_timeout_sec: L.mcpCallMs / 1000,
      },
    ]),
  );
  return { settings: overrides({ ...own, mcp_servers: servers, ...local }), values };
}

/** A line of Codex's list of its features: its name, its stage (a word or more) and whether it is on. */
const FEATURE_LINE = /^(\S+)\s+(\S.*?)\s+(true|false)$/;

/**
 * Why Codex's features, as it lists them under its settings, don't run here, or null: each it is given stands as
 * given, and none other is on but those the core lets be (codex-features.ts). One it lists as removed does nothing.
 */
function unfitFeatures(listed: string | null): string | null {
  const features = new Map<string, { on: boolean; removed: boolean }>();
  for (const line of (listed ?? '').split('\n')) {
    const [, name, stage, on] = FEATURE_LINE.exec(line.trim()) ?? [];
    if (name !== undefined) features.set(name, { on: on === 'true', removed: stage === 'removed' });
  }
  if (!features.size) return "couldn't list its features";
  const given: Record<string, boolean> = CODEX_FEATURES;
  const standsAsGiven = (name: string) => {
    const feature = features.get(name);
    return feature !== undefined && (feature.removed || feature.on === given[name]);
  };
  const decided = (name: string) => name in given || CODEX_FEATURES_ON.has(name);
  const unset = Object.keys(given).filter((name) => !standsAsGiven(name));
  const undecided = [...features]
    .filter(([name, feature]) => feature.on && !feature.removed && !decided(name))
    .map(([name]) => name);
  const why = [
    unset.length ? `doesn't take ${unset.join(', ')} as the core sets them` : '',
    undecided.length ? `turns on ${undecided.join(', ')}, which core hasn't decided on` : '',
  ].filter(Boolean);
  return why.length ? `${why.join(', and ')}: it runs once the core is made for this version` : null;
}

/** Codex's own list of its features under the features a run gives it, and why they don't run here. */
export const codexFeatures = {
  args: ['features', 'list', ...overrides({ features: CODEX_FEATURES }).flatMap((setting) => ['--config', setting])],
  unfit: unfitFeatures,
};

/** The cells' texts, then the person's words, set apart by a rule, and the files given with them; pictures to see too. */
function inputOf(spec: RunSpec): UserInput[] {
  const text = [spec.systemPrompt.trim(), promptOf(spec)].filter(Boolean).join('\n\n---\n\n');
  const pictures = (spec.attachments ?? [])
    .filter((a) => PICTURES.test(a.type))
    .map((a): UserInput => ({ type: 'local_image', path: a.path }));
  return [{ type: 'text', text }, ...pictures];
}

/** One run of Codex, to its end. */
export async function runCodex(
  t: Turn,
  o: { models: Record<ModelTier, string>; signedOut: string },
): Promise<RunResult> {
  const { spec } = t;
  const tierModel = isTier(spec.model) ? o.models[spec.model] : spec.model;
  const model = t.inference ? t.inference.model : tierModel;
  const effort = EFFORTS.find((e) => e === spec.effort);
  const { settings: configOverrides, values } = settingsFor(t);
  // Its environment as given, nothing of this process's besides: the SDK passes on no other.
  const env = Object.fromEntries(
    Object.entries({ ...t.env, ...values }).filter((e): e is [string, string] => e[1] !== undefined),
  );
  const codex = new Codex({ codexPathOverride: t.program, env, configOverrides });
  const options: ThreadOptions = {
    workingDirectory: spec.cwd,
    skipGitRepoCheck: true,
    ...(model ? { model } : {}),
    ...(effort ? { modelReasoningEffort: effort } : {}),
  };
  const thread = spec.resume ? codex.resumeThread(spec.sessionId, options) : codex.startThread(options);
  const report = new Report(t, model, effort);
  // What it says once its run has ended is no one's.
  let over = false;
  try {
    const { events } = await thread.runStreamed(inputOf(spec), { signal: t.signal });
    const read = (async () => {
      for await (const e of events) if (!over) report.event(e);
    })();
    await stoppedWithin(read, t.signal);
  } catch (err) {
    report.broke(err);
  }
  over = true;
  return report.ending(o.signedOut);
}

/**
 * Its run read to the end, or for a grace once it was stopped: its SDK asks it to end (SIGTERM) and keeps its process to
 * itself, so a Codex that doesn't end then holds its run no longer.
 */
function stoppedWithin(read: Promise<void>, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    let grace: NodeJS.Timeout | undefined;
    const stopped = () => {
      grace = setTimeout(() => reject(new Error("Codex didn't end when it was stopped")), L.exitGraceMs);
    };
    if (signal.aborted) stopped();
    else signal.addEventListener('abort', stopped, { once: true });
    read.then(resolve, reject).finally(() => {
      clearTimeout(grace);
      signal.removeEventListener('abort', stopped);
    });
  });
}

/**
 * An item its SDK doesn't name, as Codex sends it: one a newer Codex adds (its code mode's, its helpers'), reported by
 * its type, with the server and tool it calls where it says them.
 */
type OtherItem = { id?: unknown; type?: unknown; status?: unknown; server?: unknown; tool?: unknown };

/** One run as Codex reports it: its reply, its commands, edits and tool calls, its usage, what it couldn't write. */
class Report {
  private text = '';
  private reported = new Set<string>();
  /** The calls whose end was said. */
  private ended = new Set<string>();
  private out: ReturnType<typeof stretches>;
  private usage?: Usage;
  /** Why its turn failed, else the last error it said on the way, which it may have got past. */
  private failed?: string;
  private said?: string;
  private refused = new Set<string>();

  constructor(
    private t: Turn,
    private model: string,
    private effort: string | undefined,
  ) {
    this.out = stretches((p) => t.progress(p));
  }

  event(e: ThreadEvent): void {
    switch (e.type) {
      case 'thread.started':
        this.out.say({ type: 'session', sessionId: e.thread_id });
        // Its model when the run chose one: Codex doesn't say which it runs on otherwise.
        this.out.say({
          type: 'settings',
          settings: withValues([
            { id: 'model', name: 'Model', value: this.model },
            ...(this.effort ? [{ id: 'effort', name: 'Reasoning effort', value: this.effort }] : []),
          ]),
        });
        return;
      case 'item.started':
      case 'item.updated':
        return this.item(e.item, false);
      case 'item.completed':
        return this.item(e.item, true);
      case 'turn.completed':
        this.usage = e.usage;
        return;
      case 'turn.failed':
        this.failed = e.error.message;
        return;
      case 'error':
        this.said = e.message;
        return;
      // A turn begun says nothing its first item doesn't.
      case 'turn.started':
        return;
    }
  }

  /** Its program's end, which says less than the turn it failed, when it did. */
  broke(err: unknown): void {
    this.failed ??= errorText(err);
  }

  private item(item: ThreadItem, completed: boolean): void {
    switch (item.type) {
      case 'agent_message':
        this.text = item.text;
        return this.out.say({ type: 'text', text: item.text });
      case 'command_execution': {
        const command = IN_SHELL.exec(item.command)?.[2] ?? item.command;
        this.tool(item.id, 'execute', `execute: ${command.slice(0, L.commandChars)}`);
        return this.done(item.id, completed, item.status === 'completed' && (item.exit_code ?? 0) === 0);
      }
      case 'mcp_tool_call': {
        const mcp = { server: shownName(item.server), tool: shownName(item.tool) };
        const named = shownName(`${mcp.server}.${mcp.tool}`);
        this.tool(item.id, named, named, mcp);
        return this.done(item.id, completed, item.status === 'completed' && !item.error);
      }
      case 'web_search':
        this.tool(item.id, 'websearch', `websearch "${item.query.slice(0, L.searchChars)}"`);
        return this.done(item.id, completed, true);
      case 'file_change':
        return this.changed(item, completed);
      // Its reasoning: the model at work, whose words are its own, not its reply.
      case 'reasoning':
        return this.out.think();
      // Its to-do list is its own; an error it goes on after isn't the run's, which a failed turn says.
      case 'todo_list':
      case 'error':
        return;
      default:
        return this.other(item, completed);
    }
  }

  /** A call, once; one to an MCP tool with its server and tool, which Codex gives apart. */
  private tool(id: string, tool: string, summary: string, mcp?: { server: string; tool: string }): void {
    if (this.reported.has(id)) return;
    this.reported.add(id);
    this.out.say({ type: 'tool', tool, summary, call: id, ...(mcp ? { mcp } : {}) });
  }

  /** A call's end, once it completed, once. */
  private done(id: string, completed: boolean, ok: boolean): void {
    if (!completed || !this.reported.has(id) || this.ended.has(id)) return;
    this.ended.add(id);
    this.out.say({ type: 'tool-done', call: id, ok });
  }

  /**
   * The files an edit of its writes, by their paths in its folder, from the first it says of it; once it completed,
   * those it changed, or couldn't: one outside its folder is a write refused.
   */
  private changed(item: FileChangeItem, completed: boolean): void {
    const { cwd } = this.t.spec;
    for (const change of item.changes) {
      const call = `${item.id}:${change.path}`;
      this.tool(call, 'edit', `edit ${shownPath(change.path, cwd)}`);
      if (!completed) continue;
      if (item.status === 'completed') this.out.say({ type: 'file', file: change.path });
      else if (outside(change.path, cwd)) this.refused.add(change.path);
      this.done(call, true, item.status === 'completed');
    }
  }

  /** An item its SDK doesn't name, by its type, never dropped: a call, which ends unless it says it failed. */
  private other(item: OtherItem, completed: boolean): void {
    if (typeof item.id !== 'string' || typeof item.type !== 'string') return;
    const mcp =
      typeof item.server === 'string' && typeof item.tool === 'string'
        ? { server: shownName(item.server), tool: shownName(item.tool) }
        : undefined;
    const named = mcp ? shownName(`${mcp.server}.${mcp.tool}`) : shownName(item.type);
    this.tool(item.id, named, named, mcp);
    this.done(item.id, completed, item.status !== 'failed');
  }

  /** How the run ended: its reply, or why its turn didn't end; what it spent either way. */
  ending(signedOut: string): RunResult {
    const { spec } = this.t;
    const u = this.usage;
    const result = {
      text: this.text,
      // Its input counts what it read from its cache too, which is counted on its own.
      usage: u
        ? {
            ...emptyUsage(),
            input: Math.max(0, u.input_tokens - u.cached_input_tokens),
            output: u.output_tokens,
            cacheRead: u.cached_input_tokens,
            cacheWrite5m: u.cache_write_input_tokens,
          }
        : emptyUsage(),
      costUsd: null,
      ...(this.model ? { model: this.model } : {}),
      permissionDenials: [],
      refusedWrites: [...this.refused],
    };
    if (u && !this.failed) return { ...result, ok: true };
    const why = this.failed ?? this.said ?? 'Codex ended before its turn did';
    const failed = (error: string, runtimeDown = false) => ({
      ...result,
      ok: false,
      error: error.slice(-L.errorChars),
      runtimeDown,
    });
    if (spec.resume && /no rollout found/i.test(why))
      return { ...failed(`Session ${spec.sessionId} could not be resumed: not found`), ended: 'session-not-found' };
    // Only a sign-in problem before anything was spent takes the whole runtime offline.
    if (saysSignedOut(why, SIGN_IN_RE) && !u) return failed(signedOut, true);
    return failed(why);
  }
}

// The turns under way. Each runs the owner's request on its runtime through the core: to read, in a fresh empty folder of
// its own that goes after it, with Skalet's owner tools as its one MCP server, its progress streamed as it comes. It
// ends when its run does, when DELETE /turns/<turn> cancels it, or when its client goes away, which cancels it too.
import { randomUUID } from 'node:crypto';
import { mkdir, rm } from 'node:fs/promises';
import type { ServerResponse } from 'node:http';
import { join } from 'node:path';
import type { RunHandle, RunProgress, RunResult, RunSpec } from '@skalet/core/runtime';
import { openStream, writeEvent, type Done, type TurnEvent } from './events.ts';
import { refusal, type Runtimes } from './runtimes.ts';
import type { TurnRequest } from './request.ts';

/** A turn's longest run, after which the core stops it (its clock stands still while an MCP call waits on the owner). */
const TURN_MS = 10 * 60_000;
/** Turns under way at once, each with a runtime of its own running: Skalet's own; its sidebar sends one at a time. */
export const MAX_TURNS = 4;
/** How long a run that ended has to leave its folder: the core ends its processes within its grace (3 s), then its scratch. */
const CLEANUP_MS = 10_000;
/** The most of a run's error a turn's end carries: the core's own are 800 characters at most. */
const ERROR_CHARS = 1000;

/** A turn cancelled before its run started, in the core's word for one cancelled after. */
const CANCELLED: Done = { ok: false, text: '', error: 'Cancelled', cancelled: true };
const failed = (error: string): Done => ({ ok: false, text: '', error: error.slice(0, ERROR_CHARS) });
const errorText = (err: unknown): string => (err instanceof Error ? err.message : String(err));

export interface TurnsOptions {
  runtimes: Runtimes;
  /** Where each turn's folder is made: $SKALET_APP_PRIVATE/turns. */
  folder: string;
  /** Skalet's owner tools: an MCP server over Streamable HTTP, and the token it takes. */
  tools: { url: string; token: string };
  log?: (line: string) => void;
}

interface Running {
  stop: AbortController;
  handle?: RunHandle;
}

/** A turn's event for its client, from its run's progress: its session, its reply so far, its tool calls. */
function eventOf(progress: RunProgress): TurnEvent | null {
  switch (progress.type) {
    case 'session':
      return { name: 'session', data: { session: progress.sessionId } };
    case 'text':
      return { name: 'text', data: { text: progress.text } };
    case 'tool': {
      const { tool, summary, mcp } = progress;
      return { name: 'tool', data: { tool, summary, ...(mcp ? { mcp: { server: mcp.server, tool: mcp.tool } } : {}) } };
    }
    default:
      return null;
  }
}

/** How a run ended, as its turn's end tells it. */
function doneOf(name: string, result: RunResult): Done {
  const done: Done = { ok: result.ok, text: result.text };
  if (!result.ok) done.error = (result.error || `${name} could not complete the turn.`).slice(0, ERROR_CHARS);
  if (result.cancelled) done.cancelled = true;
  if (result.ended) done.ended = result.ended;
  return done;
}

/** Waits for work to settle, or for ms at most. */
function within(work: Promise<unknown>, ms: number): Promise<void> {
  return new Promise((resolve) => {
    const timer = setTimeout(resolve, ms);
    const settled = () => {
      clearTimeout(timer);
      resolve();
    };
    work.then(settled, settled);
  });
}

export class Turns {
  /** By turn: the turns under way, which DELETE cancels. */
  private readonly running = new Map<string, Running>();
  /** Every turn's id from its start until its folder is gone: none is used twice meanwhile. */
  private readonly taken = new Set<string>();
  /** Each turn, from its start until its folder is gone. */
  private readonly lives = new Set<Promise<void>>();
  private readonly o: TurnsOptions;

  constructor(o: TurnsOptions) {
    this.o = o;
  }

  /** What a turn left in the turns' folder when an engine before this one ended in the middle of it goes. */
  async clearLeftovers(): Promise<void> {
    await rm(this.o.folder, { recursive: true, force: true, maxRetries: 2 });
    await mkdir(this.o.folder, { recursive: true, mode: 0o700 });
  }

  /** Why a turn can't start now, as an HTTP status and its words, or null when it can. */
  refused(turn: string): { status: number; error: string } | null {
    if (this.taken.has(turn)) return { status: 409, error: 'That turn is under way already.' };
    if (this.running.size >= MAX_TURNS)
      return { status: 429, error: `${MAX_TURNS} turns are under way: ask again once one has ended.` };
    return null;
  }

  /** Runs a turn to its end, streaming its events on response, and clears its folder away after. */
  run(request: TurnRequest, response: ServerResponse): Promise<void> {
    const running: Running = { stop: new AbortController() };
    this.running.set(request.turn, running);
    this.taken.add(request.turn);
    const life: Promise<void> = this.live(request, response, running).finally(() => {
      this.taken.delete(request.turn);
      this.lives.delete(life);
    });
    this.lives.add(life);
    return life;
  }

  /** Cancels a turn under way: its stream ends with done {cancelled: true}. False when there is no such turn. */
  cancel(turn: string): boolean {
    const running = this.running.get(turn);
    if (!running) return false;
    running.stop.abort();
    running.handle?.cancel();
    return true;
  }

  /** Every turn cancelled, and their folders gone. */
  async close(): Promise<void> {
    for (const turn of this.running.keys()) this.cancel(turn);
    await this.idle();
  }

  /** Waits until no turn is under way and every turn's folder is gone. */
  async idle(): Promise<void> {
    while (this.lives.size) await Promise.allSettled(this.lives);
  }

  private async live(request: TurnRequest, response: ServerResponse, running: Running): Promise<void> {
    // Its client gone before its end: the run is cancelled, as DELETE cancels it.
    response.on('close', () => {
      if (!response.writableEnded) this.cancel(request.turn);
    });
    const made: { folder?: string } = {};
    let done: Done;
    try {
      openStream(response);
      done = await this.turn(request, running, (event) => writeEvent(response, event), made);
    } catch (err) {
      done = running.stop.signal.aborted ? CANCELLED : failed(errorText(err));
    } finally {
      this.running.delete(request.turn);
    }
    writeEvent(response, { name: 'done', data: done });
    response.end();
    let outcome = 'failed';
    if (done.cancelled) outcome = 'cancelled';
    else if (done.ok) outcome = 'answered';
    this.o.log?.(`Turn ${request.turn} on ${request.runtime}: ${outcome}.`);
    await this.clear(made.folder, running.handle);
  }

  /** A turn's run, once its runtime is ready: what it reports goes to emit, and how it ended is returned. */
  private async turn(
    request: TurnRequest,
    running: Running,
    emit: (event: TurnEvent) => void,
    made: { folder?: string },
  ): Promise<Done> {
    const { signal } = running.stop;
    const local = this.o.runtimes.get(request.runtime);
    if (!local) return failed(`There is no ${request.runtime} here.`);
    const status = await this.o.runtimes.status(local);
    if (signal.aborted) return CANCELLED;
    if (!status.ready || 'unavailable' in local) return failed(refusal(local, status));
    try {
      await local.prepare?.(signal);
    } catch (err) {
      return signal.aborted ? CANCELLED : failed(errorText(err));
    }
    if (signal.aborted) return CANCELLED;
    // Fresh and empty: no other turn has this id while this one's folder is there (taken).
    const folder = join(this.o.folder, request.turn);
    await mkdir(this.o.folder, { recursive: true, mode: 0o700 });
    await mkdir(folder, { mode: 0o700 });
    made.folder = folder;
    let over = false;
    const handle = local.runtime.run(this.spec(request, folder), (progress) => {
      const event = over ? null : eventOf(progress);
      if (event) emit(event);
    });
    running.handle = handle;
    if (signal.aborted) handle.cancel();
    const result = await handle.done.finally(() => {
      over = true;
    });
    if (!result.ok) this.o.runtimes.forget(local.id);
    return doneOf(local.name, result);
  }

  /** The run the core is asked for: to read in its folder, with the owner tools, which learn the turn from their address. */
  private spec(request: TurnRequest, cwd: string): RunSpec {
    const tools = new URL(this.o.tools.url);
    tools.searchParams.set('turn', request.turn);
    return {
      cwd,
      prompt: request.prompt,
      // Nothing of Skalet's own in the agent's context: what the person asks goes to the runtime as it is, with its
      // own instructions and the tools' own descriptions.
      systemPrompt: '',
      model: request.model,
      ...(request.effort ? { effort: request.effort } : {}),
      sessionId: request.session || randomUUID(),
      resume: request.session !== '',
      mcpServers: [
        {
          name: 'skalet',
          transport: 'http',
          url: tools.href,
          headers: { authorization: `Bearer ${this.o.tools.token}` },
        },
      ],
      purpose: 'read',
      timeoutMs: TURN_MS,
    };
  }

  /** A turn's folder gone, once its run has left it (the core's processes ended, its scratch gone) or CLEANUP_MS passed. */
  private async clear(folder: string | undefined, handle: RunHandle | undefined): Promise<void> {
    if (handle?.cleaned) await within(handle.cleaned, CLEANUP_MS);
    if (!folder) return;
    await rm(folder, { recursive: true, force: true, maxRetries: 2 }).catch((err: unknown) => {
      this.o.log?.(`A turn's folder stays, ${folder}: ${errorText(err)}`);
    });
  }
}

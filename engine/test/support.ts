// What the engine's tests share: a runtime standing in for the core's, which records each run it is asked for and lets
// its test drive it; an engine on a port of its own with the runtimes it is given; and a reader of a turn's events.
import { existsSync, mkdtempSync, readdirSync, rmSync } from 'node:fs';
import type { AddressInfo } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import type { TestContext } from 'node:test';
import { setTimeout as sleep } from 'node:timers/promises';
import {
  emptyUsage,
  type RunHandle,
  type RunProgress,
  type RunResult,
  type RunSpec,
  type Runtime,
  type RuntimeHealth,
} from '@skalet/core/runtime';
import { SYSTEM_PROMPT } from '../src/agents.ts';
import { Runtimes, type LocalRuntime, type RuntimeId } from '../src/runtimes.ts';
import { engineServer } from '../src/server.ts';
import { Turns } from '../src/turns.ts';

export const TOKEN = 'the-proxy-token-skalet-gave-the-engine';
export const AUTH = { 'x-skalet-proxy': TOKEN };
export const TOOLS = { url: 'http://127.0.0.1:4100/api/owner/mcp', token: 'the-owner-tools-token' };
export const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

/** One run a FakeRuntime was asked for, which its test drives: what it reports, and how it ends. */
export class FakeRun {
  readonly spec: RunSpec;
  /** Its folder as the run started: whether it was there, and what it held. */
  readonly folder: { there: boolean; holds: string[] };
  readonly handle: RunHandle;
  cancels = 0;
  private readonly onProgress: (progress: RunProgress) => void;
  private readonly ended = Promise.withResolvers<RunResult>();

  constructor(spec: RunSpec, onProgress: (progress: RunProgress) => void) {
    this.spec = spec;
    this.onProgress = onProgress;
    const there = existsSync(spec.cwd);
    this.folder = { there, holds: there ? readdirSync(spec.cwd) : [] };
    // As the core's: what it left is gone once it has ended.
    const cleaned = this.ended.promise.then(() => undefined);
    this.handle = {
      done: this.ended.promise,
      cleaned,
      cancel: () => {
        this.cancels += 1;
        this.finish({ ok: false, cancelled: true, error: 'Cancelled' });
      },
    };
  }

  report(progress: RunProgress): void {
    this.onProgress(progress);
  }

  finish(result: Partial<RunResult> = {}): void {
    this.ended.resolve({ ok: true, text: '', usage: emptyUsage(), costUsd: null, permissionDenials: [], ...result });
  }
}

/** A runtime that answers its health as it is told, and records each run, which its test (or `script`) drives. */
export class FakeRuntime implements Runtime {
  readonly kind = 'fake';
  readonly runs: FakeRun[] = [];
  checks = 0;
  answer: RuntimeHealth;
  private readonly script: ((run: FakeRun) => void) | undefined;

  constructor(answer: Partial<RuntimeHealth> = {}, script?: (run: FakeRun) => void) {
    this.answer = { ok: true, checkedAt: 0, detail: 'Ready, and fake.', ...answer };
    this.script = script;
  }

  health(): Promise<RuntimeHealth> {
    this.checks += 1;
    return Promise.resolve(this.answer);
  }

  run(spec: RunSpec, onProgress: (progress: RunProgress) => void): RunHandle {
    const run = new FakeRun(spec, onProgress);
    this.runs.push(run);
    const script = this.script;
    if (script) queueMicrotask(() => script(run));
    return run.handle;
  }

  /** The run it was asked for at index, once it was. */
  async nth(index: number): Promise<FakeRun> {
    for (;;) {
      const run = this.runs[index];
      if (run) return run;
      await sleep(5);
    }
  }
}

const NAMES: Record<RuntimeId, string> = { 'claude-code': 'Claude Code', codex: 'Codex' };

/** A runtime on a runtime, with the words its sign-in has. */
export function runtime(
  id: RuntimeId,
  runtime: Runtime,
  more: Partial<Pick<LocalRuntime, 'prepare'>> = {},
): LocalRuntime {
  return { id, name: NAMES[id], signIn: `Sign in to ${NAMES[id]} in Skalet's settings.`, runtime, ...more };
}

export interface TestEngine {
  url: string;
  turns: Turns;
  runtimes: Runtimes;
  /** The engine's private folder: each turn's folder is in turns/. */
  root: string;
}

/** An engine on a port of its own, with its runtimes, gone after the test with what it kept. */
export async function startEngine(t: TestContext, list: LocalRuntime[]): Promise<TestEngine> {
  const root = mkdtempSync(join(tmpdir(), 'skalet-engine-test-'));
  const runtimes = new Runtimes(list);
  const turns = new Turns({ runtimes, folder: join(root, 'turns'), tools: TOOLS, systemPrompt: SYSTEM_PROMPT });
  await turns.clearLeftovers();
  const server = engineServer({ token: TOKEN, runtimes, turns });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  t.after(async () => {
    await turns.close();
    server.closeAllConnections();
    await new Promise((resolve) => server.close(resolve));
    rmSync(root, { recursive: true, force: true });
  });
  const { port } = server.address() as AddressInfo;
  return { url: `http://127.0.0.1:${port}`, turns, runtimes, root };
}

/** A turn's body, as Skalet's launcher sends one. */
export function turnBody(more: Record<string, unknown> = {}): Record<string, unknown> {
  return { turn: 'turn0001', runtime: 'claude-code', prompt: 'What apps do I have?', ...more };
}

/** POST /turns, through Skalet, with a body as it is given: JSON, unless it is text or bytes already. */
export function postTurn(engine: TestEngine, body: unknown, headers: Record<string, string> = {}): Promise<Response> {
  const sent = typeof body === 'string' || body instanceof Uint8Array ? body : JSON.stringify(body);
  return fetch(`${engine.url}/turns`, {
    method: 'POST',
    headers: { ...AUTH, 'content-type': 'application/json', ...headers },
    body: sent,
  });
}

export interface StreamEvent {
  name: string;
  data: unknown;
}

/** A turn's events as they come: each `event:` with its one `data:` line. */
export class Events {
  private readonly reader: ReadableStreamDefaultReader<Uint8Array>;
  private readonly decoder = new TextDecoder();
  private buffer = '';

  constructor(response: Response) {
    if (!response.body) throw new Error('The response has no body.');
    this.reader = response.body.getReader();
  }

  /** The next event, or null once the stream has ended. */
  async next(): Promise<StreamEvent | null> {
    for (;;) {
      const end = this.buffer.indexOf('\n\n');
      if (end >= 0) {
        const block = this.buffer.slice(0, end);
        this.buffer = this.buffer.slice(end + 2);
        const name = /^event: (.*)$/m.exec(block)?.[1] ?? '';
        const data: unknown = JSON.parse(/^data: (.*)$/m.exec(block)?.[1] ?? 'null');
        return { name, data };
      }
      const { done, value } = await this.reader.read();
      if (done) return null;
      this.buffer += this.decoder.decode(value, { stream: true });
    }
  }

  /** Every event left, to the stream's end. */
  async rest(): Promise<StreamEvent[]> {
    const events: StreamEvent[] = [];
    for (let event = await this.next(); event; event = await this.next()) events.push(event);
    return events;
  }
}

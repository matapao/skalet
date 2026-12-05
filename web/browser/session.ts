// The app asks the gateway for an isolated turn. The service account owns the folder it works in and Skalet manages the provider sign-in.
import { hostFetch, refusal } from './host.ts';

type RuntimeId = 'claude-code' | 'codex';

type SessionRequest = {
  runtime: RuntimeId;
  prompt: string;
  session?: string;
  model?: string;
  effort?: string;
  /**
   * Exact owner-enabled tool names granted for this turn. An app defaults to an empty list. A connector tool given
   * mode 'ask' is held for the person at each call (held.ts): the agent hears it was held, and nothing is sent.
   */
  tools?: readonly (string | { name: string; mode?: 'on' | 'ask'; wait?: number })[];
  /**
   * Grant the tools named that are there now and leave out the rest, which the `turn` event names (`unavailable`),
   * where a tool not there otherwise refuses the turn.
   */
  skipUnavailable?: boolean;
  /** The app's own words for the runtime, kept apart from the prompt. Skalet adds none of its own. */
  instructions?: readonly string[];
  /**
   * Functions the turn offers its agent, as `<app>__<name>`, answered here while the turn runs: the input is held to
   * `input` (an object's JSON Schema) before `answer` gets it, and what `answer` returns goes back to the agent, or
   * what it throws, as an error. A call nobody answers within ten minutes, or when the turn ends, fails.
   */
  functions?: readonly TurnFunction[];
  /**
   * What the turn's agents work with, arranged in nodes, the turn's own agent starting in `entry`: it is told the
   * outline in these words, and lists every tool it sees, however many (how it finds among them is its runtime's); a
   * node that answers on its own is one of those tools, `<app>__<id>`. Every tool and function the turn gives is
   * exported by a node under the entry. `mostAsks` bounds the calls of nodes that answer on their own, by all the
   * turn's agents together.
   */
  graph?: { entry: string; nodes: readonly GraphNode[]; mostAsks?: number };
  /**
   * The app's name for where the turn works: Skalet places the folder, its sessions resume there, one turn at a time,
   * and its held calls and grants are keyed by it. 'none': a turn with no folder of its own (a scratch folder removed
   * after), no tools or session.
   */
  folder?: string;
  /**
   * Files of the turn's named `folder` (put there with `folderFiles`) the turn is given, at most 32: each a regular
   * file reached through no link, by its `path` below the folder as `folderFiles` names one (1,024 bytes at most),
   * shown by its `name` (255 bytes at most, its path's last part when none), of its MIME `type` (255 bytes at most, no
   * parameters). On a session's first turn the runtime gets the prompt, a blank line, then each file as a Markdown
   * link to it, `[name](file:///…)`, a line each, and Codex each picture (`image/png`, `image/jpeg`, `image/gif`,
   * `image/webp`) as an image too. A resumed turn is told none. A file the turn can't be given, or no named folder,
   * refuses the turn.
   */
  files?: readonly TurnFile[];
  /**
   * Every event of the turn's stream but its function calls, as it comes: `turn` (`{turn, unavailable?}`, its id and
   * the tools left out of it), `text`, `ask` (a node an
   * agent asked: `{id, node, state: 'started' | 'text' | 'done', from?, arguments?, text?, ok?, error?}`, `from` the
   * ask that asked it, absent when the turn's own agent did, `arguments` what it was given), `tool` (a call of a
   * connector's tool, once it ends: `{id, ask?, name, connection?, tool?, meta?, arguments, ok, result}`, `name` as the
   * turn grants it, `connection` and `tool` its connection and the tool's own name there, `meta` the tool's `_meta` as
   * its server defines it, `result` the MCP CallToolResult as the agent got it: a call held for the person is the
   * answer when it was decided while the agent waited, else that it was held), and what else Skalet sends. Never sent.
   */
  onEvent?: (event: string, data: Record<string, unknown>) => void;
};
/** A node: a combination of context, the tools and nodes it exports, and a runtime, holding at least one of them. */
type GraphNode = {
  id: string;
  /** Without a title or description, a node is no line of the outline: what it holds is told at its place. */
  title?: string;
  description?: string;
  /**
   * The node's words for the agents at it, under it, and that see it: the turn's agent gets the entry's and those of
   * the nodes it sees ahead of the turn's own, and a node's own agent those of every node above it, its node's, then
   * those of the nodes it sees.
   */
  instructions?: readonly string[];
  /**
   * Tool names, other nodes' ids, and a connection's resources (`skalet://connections/<id>` for all of them,
   * `skalet://connections/<id>/<address>` for one): the app's functions by its own names too (`label`, not
   * `<app>__label`). A name the turn doesn't give is left out.
   */
  exports?: readonly string[];
  /**
   * Makes the node answer on its own: its own agent, on this runtime, model and effort, in a new session, working in
   * the calling turn's folder read-only, works with what the node exports, and an agent that sees the node calls it as
   * one of the app's tools, `<app>__<id>`, in the node's title and description, without seeing inside. Such a node
   * needs a title or description, an id as a function's name, and isn't the entry.
   */
  run?: { runtime: RuntimeId; model?: 'fast' | 'balanced' | 'strong'; effort?: string };
  /**
   * The JSON Schema of the object a caller gives a node that answers on its own: its agent gets it as its prompt, as
   * JSON. Left out, the caller gives `{question}`, at most 4,000 characters, and its agent gets the question.
   */
  input?: Record<string, unknown>;
};
/** A file of the turn's folder: its path below the folder, the name it is shown by, and its MIME type. */
type TurnFile = { path: string; name?: string; type?: string };
type TurnFunction = {
  name: string;
  description: string;
  input: Record<string, unknown>;
  /** The JSON Schema of an object every answer holds to: the agent sees it as the tool's outputSchema. */
  output?: Record<string, unknown>;
  annotations?: { readOnlyHint?: boolean; destructiveHint?: boolean; idempotentHint?: boolean };
  /** `call.ask` is the ask whose agent made the call, when a node's own agent did. */
  answer: (args: Record<string, unknown>, signal?: AbortSignal, call?: { ask?: string }) => unknown;
};
type SessionResult = { ok: boolean; text: string; session?: string; error?: string; cancelled?: boolean };
/** onSession hears the runtime's session as soon as the turn has one, so a page that reloads can resume it. */
type RunSession = (
  request: SessionRequest,
  signal?: AbortSignal,
  onSession?: (session: string) => void,
) => Promise<SessionResult>;
type SessionInfo = {
  isolatedRunnerAvailable: boolean;
  problem: string;
  runtimes: RuntimeId[];
  /** Whether each of them can run a turn here, and why not: a turn on one that can't is refused with the same. */
  ready: Partial<Record<RuntimeId, { ready: boolean; detail?: string }>>;
  tools: string[];
  /** Where Skalet keeps apps' folders now, to show: it may move, and nothing finds a folder by it. */
  folders?: string;
};
type FolderOperation = 'list' | 'read' | 'write' | 'mkdir';
/**
 * A named folder (`folder` as its turns name it: one no turn has used is not found to read, and a write or mkdir makes
 * it, for files its first turn finds), below it only: a listing's `{name, directory}[]`, a file's bytes, 8 MiB at
 * most, or 204 for a write, which puts `body` in its place whole, or a mkdir, each in a folder that is there. A page writes nothing hidden: runtimes keep their state and settings there.
 * Rejects with Skalet's reason when it refused, or found nothing.
 */
type FolderFiles = (folder: string, op: FolderOperation, path: string, body?: BodyInit, signal?: AbortSignal) => Promise<Response>;
/**
 * Removes a named folder outright (`folder` as its turns name it), with all Skalet keeps for it: its files, its
 * sessions, which no turn resumes after, and its held calls. Nothing is kept. A turn there that is stopping (its
 * `runSession` aborted) is waited for, five seconds at most; one still going refuses it (409), as one that hasn't
 * stopped by then. Resolves once the folder is gone; rejects with Skalet's reason and its `status`: 404 for a folder
 * the app hasn't.
 */
type RemoveFolder = (folder: string, signal?: AbortSignal) => Promise<void>;
type SessionGateway = {
  runSession: RunSession;
  sessionInfo: (signal?: AbortSignal) => Promise<SessionInfo>;
  folderFiles: FolderFiles;
  removeFolder: RemoveFolder;
};

/** Called on the app's front. Aborting consumption also cancels the runtime's turn. */
export function sessionClient(url: string): SessionGateway {
  const headers: Record<string, string> = { 'content-type': 'application/json' };
  async function call(init: RequestInit) {
    const response = await hostFetch(url, { ...init, headers });
    if (!response.ok) throw new Error(await refusal(response, 'The session could not start.'));
    return response;
  }
  // A folder's request Skalet refused, in its words, with its status.
  async function folderRefused(response: Response, fallback: string) {
    return Object.assign(new Error(await refusal(response, fallback)), { status: response.status });
  }
  return {
    async sessionInfo(signal) {
      const response = await call(signal ? { signal } : {});
      return (await response.json()) as SessionInfo;
    },
    async folderFiles(folder, op, path, body, signal) {
      const changes = op === 'write' || op === 'mkdir';
      const response = await hostFetch(url + '?' + new URLSearchParams({ folder, op, path }).toString(), {
        cache: 'no-store',
        ...(changes ? { method: 'POST', body: body ?? '' } : {}),
        ...(signal ? { signal } : {}),
      });
      if (!response.ok) throw await folderRefused(response, 'Skalet could not reach the folder.');
      return response;
    },
    async removeFolder(folder, signal) {
      const response = await hostFetch(url + '?' + new URLSearchParams({ folder }).toString(), {
        method: 'DELETE',
        ...(signal ? { signal } : {}),
      });
      if (!response.ok) throw await folderRefused(response, 'Skalet could not remove the folder.');
    },
    async runSession(request, signal, onSession) {
      const { functions, onEvent, ...rest } = request;
      const offered = functions?.map(({ answer: _, ...spec }) => spec);
      const body = JSON.stringify(offered?.length ? { ...rest, functions: offered } : rest);
      const response = await call({ method: 'POST', body, ...(signal ? { signal } : {}) });
      // Each call is answered as it comes, while the stream goes on; its answer goes to the gateway, never the stream.
      const answer = async (fields: Record<string, unknown>) => {
        const fn = functions?.find((f) => f.name === fields.name);
        let reply: { result: unknown } | { error: string };
        try {
          if (!fn) throw new Error('This turn offers no such function.');
          const args = fields.arguments && typeof fields.arguments === 'object' ? fields.arguments : {};
          const call = typeof fields.ask === 'string' ? { ask: fields.ask } : {};
          reply = { result: (await fn.answer(args as Record<string, unknown>, signal, call)) ?? null };
        } catch (err) {
          reply = { error: (err instanceof Error && err.message) || 'The app could not answer.' };
        }
        await hostFetch(url + '/answer', {
          method: 'POST',
          headers,
          body: JSON.stringify({ id: fields.id, ...reply }),
        }).catch(() => undefined);
      };
      if (!response.body) throw new Error('The session ended without a result.');
      const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
      let session: string | undefined;
      let buffered = '';
      try {
        for (;;) {
          const part = await reader.read();
          if (part.done) throw new Error('The session ended without a result.');
          buffered += part.value;
          // An event's end is in what just came, or straddles it: what came before holds none.
          let from = Math.max(0, buffered.length - part.value.length - 1);
          let next: number;
          while ((next = buffered.indexOf('\n\n', from)) >= 0) {
            const event = buffered.slice(0, next);
            buffered = buffered.slice(next + 2);
            from = 0;
            const lines = event.split('\n');
            const kind = lines
              .find((line) => line.startsWith('event:'))
              ?.slice(6)
              .trim();
            if (!kind) continue;
            const data: unknown = JSON.parse(
              lines
                .filter((line) => line.startsWith('data:'))
                .map((line) => line.slice(5))
                .join('\n'),
            );
            if (!data || typeof data !== 'object') throw new Error('Invalid session event.');
            const fields = data as Record<string, unknown>;
            if (kind === 'call' && typeof fields.id === 'string') void answer(fields);
            if (kind !== 'call') onEvent?.(kind, fields);
            if (kind === 'session' && typeof fields.session === 'string' && fields.session !== session) {
              session = fields.session;
              onSession?.(session);
            }
            if (kind === 'done' && typeof fields.ok === 'boolean' && typeof fields.text === 'string') {
              return {
                ok: fields.ok,
                text: fields.text,
                ...(session ? { session } : {}),
                ...(typeof fields.error === 'string' ? { error: fields.error } : {}),
                ...(fields.cancelled === true ? { cancelled: true } : {}),
              };
            }
          }
        }
      } finally {
        await reader.cancel();
      }
    },
  };
}

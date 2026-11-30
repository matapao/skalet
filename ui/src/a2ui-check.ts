// A2UI messages checked as A2UI itself checks them (its own schemas, @a2ui/web_core's v0.9), bounded first so that no
// schema walks more than surface-limits.ts allows: what an agent sends a window (server-to-client), and what a window
// sends back of what the person did or of what it could not draw (client-to-server). Shared by the server and the
// renderer, so nothing else here.
import { A2uiClientMessageSchema, A2uiMessageListSchema } from '@a2ui/web_core/v0_9';
import { pointerOf, unsafePath, type A2uiMessage } from './surface-stream.js';
import { withinSurfaceLimits } from './surface-limits.js';

/** A message a window sends back, as A2UI defines it: the person's action in a surface, or an error of the window's. */
export type A2uiClientMessage = { version: string; action?: Record<string, unknown>; error?: Record<string, unknown> };
export type Checked<T> = { ok: true; value: T } | { ok: false; errors: string[] };

/** The longest a batch of messages may be, as JSON: a surface of the most nodes surface-limits.ts allows, with room. */
export const MAX_BATCH_CHARS = 4_000_000;
/** The longest one message a window sends back may be, as JSON: an action's context, or an error, is small. */
export const MAX_CLIENT_CHARS = 64_000;
/** At most this many issues are said of one batch: the first ones are what an agent needs to correct it. */
const MOST_ISSUES = 8;

/** A value's length as JSON, or Infinity for what JSON cannot hold. */
export function jsonLength(value: unknown): number {
  try {
    return JSON.stringify(value)?.length ?? Infinity;
  } catch {
    return Infinity;
  }
}

type Issue = { path: (string | number)[]; message: string };
const said = (issues: readonly Issue[]) =>
  issues.slice(0, MOST_ISSUES).map((i) => `${i.path.length ? '/' + i.path.join('/') : '/'}: ${i.message}`);

/** Server-to-client messages (createSurface, updateComponents, updateDataModel, deleteSurface), as A2UI's schema reads
 *  them; refused whole when one of them is wrong, or when the batch is larger than the limits. */
export function checkMessages(messages: unknown): Checked<A2uiMessage[]> {
  if (!Array.isArray(messages)) return { ok: false, errors: ['/: a list of A2UI messages'] };
  if (jsonLength(messages) > MAX_BATCH_CHARS || !withinSurfaceLimits(messages))
    return { ok: false, errors: ['/: the messages exceed the rendering limits; send fewer, or a smaller surface'] };
  const parsed = A2uiMessageListSchema.safeParse(messages);
  if (!parsed.success) return { ok: false, errors: said(parsed.error.issues) };
  // a path through __proto__, constructor or prototype would write to every object of the process that applies it
  const unsafe = (messages as { updateDataModel?: { path?: unknown } }[]).flatMap((m, i) => {
    const path = m.updateDataModel?.path;
    if (typeof path !== 'string' || !unsafePath(path)) return [];
    return pointerOf(path)
      ? [`/${i}/updateDataModel/path: ${path} names __proto__, constructor or prototype, which no write goes through`]
      : [
          `/${i}/updateDataModel/path: ${path} isn't a JSON Pointer: it begins with /, has no empty segment, and a ~ is ~0 or ~1`,
        ];
  });
  return unsafe.length
    ? { ok: false, errors: unsafe }
    : { ok: true, value: structuredClone(messages) as A2uiMessage[] };
}

/** A client-to-server message (an action, or an error), as A2UI's schema reads it; refused when it is wrong or large. */
export function checkClientMessage(message: unknown): Checked<A2uiClientMessage> {
  if (jsonLength(message) > MAX_CLIENT_CHARS || !withinSurfaceLimits(message))
    return { ok: false, errors: ['/: the message exceeds the limits'] };
  const parsed = A2uiClientMessageSchema.safeParse(message);
  return parsed.success
    ? { ok: true, value: structuredClone(message) as A2uiClientMessage }
    : { ok: false, errors: said(parsed.error.issues) };
}

/** The surface a client message is about: its action's, or its error's. */
export function clientSurfaceOf(message: A2uiClientMessage): string | undefined {
  const id = (message.action ?? message.error)?.surfaceId;
  return typeof id === 'string' ? id : undefined;
}

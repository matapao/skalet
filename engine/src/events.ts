// A turn's events as Skalet's launcher reads them: server-sent events, each one whole, its data one line of JSON, and
// sent at once. The stream ends after `done`.
import type { ServerResponse } from 'node:http';

/** How a turn ended: its reply, or why there is none. */
export interface Done {
  ok: boolean;
  text: string;
  error?: string;
  cancelled?: boolean;
  /** Why it ended without its reply, where the core knows it for certain: timed-out, usage-limit, max-turns, session-not-found. */
  ended?: string;
}

export type TurnEvent =
  | { name: 'session'; data: { session: string } }
  /** The reply so far, whole. */
  | { name: 'text'; data: { text: string } }
  | { name: 'tool'; data: { tool: string; summary: string; mcp?: { server: string; tool: string } } }
  | { name: 'done'; data: Done };

/** Starts a turn's stream: its status and headers go at once, before its first event. */
export function openStream(response: ServerResponse): void {
  response.writeHead(200, {
    'content-type': 'text/event-stream; charset=utf-8',
    'cache-control': 'no-store',
    'x-content-type-options': 'nosniff',
  });
  response.flushHeaders();
}

/** One event, written whole while its client is there: JSON.stringify writes no line break, so its data is one line. */
export function writeEvent(response: ServerResponse, event: TurnEvent): void {
  if (response.writableEnded || response.destroyed) return;
  response.write(`event: ${event.name}\ndata: ${JSON.stringify(event.data)}\n\n`);
}

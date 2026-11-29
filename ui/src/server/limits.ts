// The server's limits, each with the reason for its value. The limits of a batch of A2UI messages and of one client
// message are beside their checks (a2ui-check.ts, surface-limits.ts); an app's message from its frame is bounded by the
// window's bridge before it comes here.

/** At most this many surfaces in one session: a window shows a few at a time, and an agent past this is one that never
 *  deletes the surfaces it is done with. */
export const MAX_SURFACES = 64;
/** At most this many of the window's messages (the person's actions, its errors) kept for the agent; past it the
 *  oldest go, and are counted. A person acts at a person's pace: this is minutes of steady clicking unread. */
export const MAX_QUEUED = 256;
/** The longest a2ui_read waits for the window's first message, in milliseconds: under the minute most MCP clients wait
 *  for a tool call, so a read never outlasts its caller. */
export const MAX_WAIT_MS = 30_000;
/** At most this many data-model prefixes a host keeps for itself: a host names a few places it fills (its records'
 *  results, say), not a map of every path. */
export const MAX_HOST_PATHS = 16;
/** The longest such prefix, in characters: a JSON Pointer a few levels deep, not data. */
export const MAX_HOST_PATH_CHARS = 200;
/** At most this many messages in one a2ui_send: the most one array may hold (surface-limits.ts). */
export const MAX_SEND_MESSAGES = 8192;

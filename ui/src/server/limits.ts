import { MAX_BATCH_CHARS } from '../a2ui-check.js';
import { MAX_LIST_ITEMS } from '../surface-limits.js';

// The server's limits, each with the reason for its value. The limits of a batch of A2UI messages and of one client
// message are beside their checks (a2ui-check.ts, surface-limits.ts); an app's message from its frame is bounded by the
// window's bridge before it comes here.

/** At most this many surfaces in one session: a window shows a few at a time, and an agent past this is one that never
 *  deletes the surfaces it is done with. */
export const MAX_SURFACES = 64;
/** At most this many components in all of a session's surfaces, kept across sends: as many as one A2UI list holds
 *  (surface-limits.ts), so a surface sent again whole fits one updateComponents, and an agent that adds components
 *  batch after batch stops here rather than at the process's memory. */
export const MAX_SESSION_COMPONENTS = MAX_LIST_ITEMS;
/** At most this many characters of JSON in all of a session's surfaces (components, data, creations), kept across
 *  sends: one batch's worth, so the snapshot a window that opens late is sent is no longer than a batch a window takes
 *  (each surface's nodes are held to surface-limits.ts as it changes). */
export const MAX_SESSION_CHARS = MAX_BATCH_CHARS;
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
export const MAX_SEND_MESSAGES = MAX_LIST_ITEMS;

// Connector calls held for the person: kept by Skalet, never sent until the app's page approves them, then sent once.
// A turn holds a call of a tool it gave mode 'ask'; the page may hold one itself. A call that may have left when
// Skalet stopped is uncertain, and is never sent again: the person says whether it arrived.
import { hostFetch } from './host.ts';

type HeldStatus = 'pending' | 'declined' | 'sending' | 'sent' | 'not-sent' | 'uncertain';
type HeldCall = {
  id: string;
  app: string;
  /** The folder the call is for, as the turn that held it names it. */
  folder?: string;
  /** The gateway's name for the tool, as a turn is granted it. */
  tool: string;
  connector: string;
  /** The tool's own name at its connector. */
  name: string;
  revision: string;
  /** The call as it was asked for. */
  arguments: Record<string, unknown>;
  /** What went in its place, when the approval gave it. */
  sent?: Record<string, unknown>;
  key?: string;
  /** The owner's own rule for the tool asks first: only they decide it, in Skalet, never the page. */
  owner?: boolean;
  status: HeldStatus;
  heldAt: string;
  decidedAt?: string;
  endedAt?: string;
  /** The connector's answer to a call that was sent. */
  result?: { content?: unknown[]; isError?: boolean; structuredContent?: Record<string, unknown> };
  /** The person ended an uncertain call. */
  settled?: boolean;
};
type HoldRequest = {
  tool: string;
  arguments: Record<string, unknown>;
  folder?: string;
  /** The app's own name for the call: two tabs holding the same key hold one call. */
  key?: string;
  revision?: string;
};
type HeldCalls = {
  list(options?: { folder?: string }, signal?: AbortSignal): Promise<HeldCall[]>;
  hold(request: HoldRequest, signal?: AbortSignal): Promise<HeldCall>;
  /**
   * Approved, the call goes once, as `sent` when given, and comes back at once as `sending`: list the calls again to
   * see it end. The same answer again is what was done.
   */
  decide(
    id: string,
    verdict: 'approve' | 'decline',
    options?: { sent?: Record<string, unknown> },
    signal?: AbortSignal,
  ): Promise<HeldCall>;
  /** The person's word on an uncertain call. Nothing is sent. */
  settle(id: string, arrived: boolean, signal?: AbortSignal): Promise<HeldCall>;
};

export function heldClient(url: string): HeldCalls {
  async function send(path: string, body: unknown, signal?: AbortSignal): Promise<HeldCall> {
    const response = await hostFetch(url + path, {
      method: 'POST',
      cache: 'no-store',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify(body),
      ...(signal ? { signal } : {}),
    });
    const reply = (await response.json().catch(() => ({}))) as { call?: HeldCall; error?: string };
    if (!response.ok || !reply.call)
      throw Object.assign(new Error(reply.error ?? 'Skalet could not record the held call.'), {
        status: response.status,
        ...(reply.call ? { call: reply.call } : {}),
      });
    return reply.call;
  }
  return {
    async list(options, signal) {
      const query = options?.folder ? '?' + new URLSearchParams({ folder: options.folder }).toString() : '';
      const response = await hostFetch(url + query, { cache: 'no-store', ...(signal ? { signal } : {}) });
      if (!response.ok) throw new Error('Skalet could not list the held calls.');
      return ((await response.json()) as { calls: HeldCall[] }).calls;
    },
    hold: (request, signal) => send('', request, signal),
    decide: (id, verdict, options, signal) =>
      send('/decision', { id, approve: verdict === 'approve', ...(options?.sent ? { sent: options.sent } : {}) }, signal),
    settle: (id, arrived, signal) => send('/settle', { id, arrived }, signal),
  };
}

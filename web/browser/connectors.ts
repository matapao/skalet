import { hostFetch } from './host.ts';

/** A question a connection's server asks in the middle of a request: MCP's elicitation/create, in form mode. */
export interface ConnectionQuestion {
  method: 'elicitation/create';
  params: { mode?: 'form'; message: string; requestedSchema: Record<string, unknown>; [key: string]: unknown };
}
/** An answer to one (MCP's ElicitResult): accept with the form's content, or decline, or cancel. */
interface ConnectionAnswer {
  action: 'accept' | 'decline' | 'cancel';
  content?: Record<string, string | number | boolean | string[]>;
}
/** Answers a connection's questions for a request: given one, its server's questions come to it, else Skalet declines them. */
type Answerer = (question: ConnectionQuestion, signal?: AbortSignal) => Promise<ConnectionAnswer>;
/** What a read or a prompt also takes: the revision the page saw, a signal, and who answers its server's questions. */
interface ConnectionOptions {
  revision?: string;
  signal?: AbortSignal;
  answer?: Answerer;
}
type Definition = { name: string; [key: string]: unknown };

interface AppConnectors {
  /** An MCP connector by its address and transport, or an API ('api') by its description's baseUrl. */
  resolve(
    endpoint: string,
    kind: 'http' | 'sse' | 'api',
    signal?: AbortSignal,
  ): Promise<{
    id: string;
    revision: string;
    instructions?: string;
    tools: { name: string; gatewayName: string; inputSchema: Record<string, unknown>; [key: string]: unknown }[];
  }>;
  list(signal?: AbortSignal): Promise<{ name: string; description: string; inputSchema: Record<string, unknown> }[]>;
  call(
    name: string,
    args: Record<string, unknown>,
    signal?: AbortSignal,
    revision?: string,
    answer?: Answerer,
  ): Promise<{ content: unknown[]; isError?: boolean; structuredContent?: Record<string, unknown> }>;
  /** A connection's resources as its server lists them now, and its resource templates, each its server's own. */
  resources(
    connection: string,
    options?: Omit<ConnectionOptions, 'answer'>,
  ): Promise<{ resources: (Definition & { uri: string })[]; resourceTemplates: (Definition & { uriTemplate: string })[] }>;
  /** One resource, by its address: the server's answer (resources/read), whole. */
  read(connection: string, uri: string, options?: ConnectionOptions): Promise<{ contents: unknown[]; [key: string]: unknown }>;
  /** A connection's prompts, each its server's definition. */
  prompts(connection: string, options?: Omit<ConnectionOptions, 'answer'>): Promise<Definition[]>;
  /** One prompt with its arguments: the server's answer (prompts/get), whole. */
  prompt(
    connection: string,
    name: string,
    args?: Record<string, string>,
    options?: ConnectionOptions,
  ): Promise<{ messages: unknown[]; description?: string; [key: string]: unknown }>;
}

export function connectorClient(url: string): AppConnectors {
  const headers: Record<string, string> = { 'content-type': 'application/json' };
  async function request(init: RequestInit, address = url) {
    const response = await hostFetch(address, { ...init, headers });
    if (init.method === 'POST' && response.status === 409)
      throw Object.assign(new Error('Skalet declined the connector call before dispatch.'), { delivery: 'not-sent' });
    if (response.status === 502) {
      const failure = (await response.json().catch(() => ({}))) as { error?: string; providerError?: unknown };
      if (failure.providerError)
        throw Object.assign(new Error(failure.error ?? 'The connection’s server answered with an error.'), {
          providerError: failure.providerError,
        });
    }
    if (!response.ok) throw new Error('The gateway could not complete the request.');
    return response;
  }
  function query(connection: string, revision?: string) {
    return '?' + new URLSearchParams(revision ? { connection, revision } : { connection }).toString();
  }
  /** Sends a request that may ask: when its server asks, Skalet's reply says input is required, and the request goes
   * again with the answer and the state Skalet gave. */
  async function asking<T>(address: string, body: Record<string, unknown>, signal?: AbortSignal, answer?: Answerer) {
    let sent = answer ? { ...body, ask: true } : body;
    for (;;) {
      const response = await request({ method: 'POST', body: JSON.stringify(sent), ...(signal ? { signal } : {}) }, address);
      const reply = (await response.json()) as {
        resultType?: string;
        requestState?: string;
        inputRequests?: { elicitation?: ConnectionQuestion };
      };
      const question = reply.inputRequests?.elicitation;
      if (!answer || reply.resultType !== 'input_required' || !question) return reply as T;
      const given = await answer(question, signal);
      sent = { ...body, requestState: reply.requestState, inputResponses: { elicitation: given } };
    }
  }
  return {
    async resolve(endpoint, kind, signal) {
      const query = new URLSearchParams({ endpoint, kind });
      const response = await request(signal ? { signal } : {}, url + '?' + query.toString());
      return (await response.json()) as Awaited<ReturnType<AppConnectors['resolve']>>;
    },
    async list(signal) {
      const response = await request(signal ? { signal } : {});
      return ((await response.json()) as { tools: Awaited<ReturnType<AppConnectors['list']>> }).tools;
    },
    async call(name, args, signal, revision, answer) {
      return asking<Awaited<ReturnType<AppConnectors['call']>>>(url, { name, arguments: args, revision }, signal, answer);
    },
    async resources(connection, options = {}) {
      const { signal } = options;
      const response = await request(signal ? { signal } : {}, url + '/resources' + query(connection, options.revision));
      return (await response.json()) as Awaited<ReturnType<AppConnectors['resources']>>;
    },
    async read(connection, uri, options = {}) {
      const body = { connection, uri, revision: options.revision };
      return asking<Awaited<ReturnType<AppConnectors['read']>>>(url + '/read', body, options.signal, options.answer);
    },
    async prompts(connection, options = {}) {
      const { signal } = options;
      const response = await request(signal ? { signal } : {}, url + '/prompts' + query(connection, options.revision));
      return ((await response.json()) as { prompts: Definition[] }).prompts;
    },
    async prompt(connection, name, args, options = {}) {
      const body = { connection, name, revision: options.revision, ...(args ? { arguments: args } : {}) };
      return asking<Awaited<ReturnType<AppConnectors['prompt']>>>(url + '/prompt', body, options.signal, options.answer);
    },
  };
}

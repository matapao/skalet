// The owner's grants to this app: shared folders and HTTPS addresses. The page reaches them through its own listener,
// which proves the owner and names the app; the grant itself, and a folder's place, stay with Skalet.
import { hostFetch } from './host.ts';

type ResourceGrant = { name: string; kind: 'folder' | 'https'; write?: boolean };
type FolderOperation = 'list' | 'read' | 'write' | 'mkdir';
/** A request for a granted address, signed by the page if the address wants a signature. */
type UpstreamRequest = {
  url: string;
  method: 'GET' | 'POST';
  /** The whole Authorization value the upstream checks, beginning `Signature `. */
  signature?: string;
  contentType?: string;
  body?: BodyInit;
};
type AppResources = {
  list(signal?: AbortSignal): Promise<ResourceGrant[]>;
  /** The upstream's own answer, errors included. Rejects only when Skalet refused or could not deliver it. */
  fetch(name: string, request: UpstreamRequest, signal?: AbortSignal): Promise<Response>;
  /** The folder's own answer: 204 for a write or mkdir, 404 for what isn't there. Rejects only when Skalet refused. */
  folder(name: string, op: FolderOperation, path: string, body?: BodyInit, signal?: AbortSignal): Promise<Response>;
};

export function resourceClient(url: string): AppResources {
  async function send(query: Record<string, string>, headers: Record<string, string>, body?: BodyInit, signal?: AbortSignal) {
    const response = await hostFetch(url + '?' + new URLSearchParams(query).toString(), {
      method: 'POST',
      cache: 'no-store',
      headers,
      ...(body === undefined ? {} : { body }),
      ...(signal ? { signal } : {}),
    });
    // Only an answer Skalet passed on carries its marker: anything else is Skalet's refusal, never the resource's.
    if (response.headers.get('x-skalet-resource-response') !== '1') {
      const reason = (await response.text().catch(() => '')).trim();
      throw Object.assign(new Error(reason || 'Skalet refused the resource request.'), { status: response.status });
    }
    return response;
  }
  return {
    async list(signal) {
      const response = await hostFetch(url, { cache: 'no-store', ...(signal ? { signal } : {}) });
      if (!response.ok) throw new Error('Skalet could not list the resources granted to this app.');
      return ((await response.json()) as { resources: ResourceGrant[] }).resources;
    },
    fetch(name, request, signal) {
      const headers: Record<string, string> = {
        'x-skalet-upstream-url': request.url,
        'x-skalet-upstream-method': request.method,
      };
      if (request.signature) headers['x-skalet-upstream-signature'] = request.signature;
      if (request.contentType) headers['content-type'] = request.contentType;
      return send({ name, op: 'fetch' }, headers, request.body, signal);
    },
    folder(name, op, path, body, signal) {
      return send({ name, op, path }, {}, body, signal);
    },
  };
}

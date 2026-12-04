// Browser entry point for an app's pages, on its owner listeners.
import { hostFetch } from './host.ts';
import { connectionClient } from './connections.ts';
import { connectorClient } from './connectors.ts';
import { heldClient } from './held.ts';
import { resourceClient } from './resources.ts';
import { sessionClient } from './session.ts';

const host = '/.skalet/host';
export const connectors = connectorClient(host + '/connectors');
export const connections = connectionClient(host + '/connections');
export const { sessionInfo, runSession, folderFiles, removeFolder } = sessionClient(host + '/session');
export const resources = resourceClient(host + '/resources');
export const held = heldClient(host + '/held');

function revisionOf(response: Response) {
  const revision = response.headers.get('etag');
  if (!revision) throw new Error('Skalet returned no app state revision.');
  return revision;
}

/** The app's owner listeners' origins, by name: each authorized when the launcher opens the app, so a page may frame them. */
export async function listeners(signal?: AbortSignal): Promise<Record<string, string>> {
  const response = await hostFetch(host + '/listeners', { cache: 'no-store', ...(signal ? { signal } : {}) });
  if (!response.ok) throw new Error('Skalet could not list this app’s listeners.');
  return ((await response.json()) as { listeners: Record<string, string> }).listeners;
}

export async function loadState(): Promise<{ value: unknown; revision: string }> {
  const response = await hostFetch(host + '/state', { cache: 'no-store' });
  if (!response.ok) throw new Error('Skalet could not load app state.');
  return { value: await response.json(), revision: revisionOf(response) };
}

export async function saveState(value: unknown, revision: string): Promise<string> {
  const response = await hostFetch(host + '/state', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json', 'If-Match': revision },
    body: JSON.stringify(value),
  });
  if (response.status === 412) throw new Error('App state changed in another window. Reload before saving.');
  if (!response.ok) throw new Error('Skalet could not save app state.');
  return revisionOf(response);
}

// The pages' calls to their own Skalet: JSON both ways, and the error message Skalet sends on failure.

import { ownerFetch } from './browser.ts';

class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

/** What Skalet answered, as its JSON value (null for no body) when the status is a success. Otherwise an ApiError with
 *  the answer's `error` when it is a string, or a message of the page's own. */
export function readAnswer(status: number, text: string): unknown {
  let value: unknown = null;
  try {
    value = text ? JSON.parse(text) : null;
  } catch {
    throw new ApiError(status, 'Skalet sent an answer that is not JSON.');
  }
  if (status < 200 || status > 299) {
    const message =
      value && typeof value === 'object' && 'error' in value && typeof value.error === 'string'
        ? value.error
        : 'Skalet could not complete that request.';
    throw new ApiError(status, message);
  }
  return value;
}

export async function api<T>(path: string, body?: unknown, method = body === undefined ? 'GET' : 'POST'): Promise<T> {
  const init: RequestInit = { method, headers: body === undefined ? {} : { 'content-type': 'application/json' } };
  if (body !== undefined) init.body = JSON.stringify(body);
  const response = await ownerFetch(path, init);
  return readAnswer(response.status, await response.text()) as T;
}

// The owner's token on the way to Skalet's service (service.ts): attached to the service, the shell adds the token to
// its requests to the service's own origins only, while its launcher proves it holds the token's hash. Who Skalet runs
// as is the person's to decide on the page that finishes Skalet's install (finishing.ts).
import type { Session } from 'electron';
import type { OwnerOrigins } from './service.js';

/** Adds the owner's token to session's requests to the service's own origins, while its launcher proves it holds the
 *  token's hash (OwnerOrigins), and takes any such header off every other request. A page's script never sees it. */
export function sendOwnerToken(session: Session, owner: OwnerOrigins) {
  session.webRequest.onBeforeSendHeaders({ urls: ['http://*/*'] }, (details, callback) => {
    const decide = async () => {
      let answer: { requestHeaders: Record<string, string> } | { cancel: true };
      try {
        answer = { requestHeaders: await owner.headers(details.url, details.requestHeaders) };
      } catch {
        answer = { cancel: true }; // never a request whose headers weren't decided
      }
      callback(answer);
    };
    void decide();
  });
}

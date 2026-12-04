import { api } from '../shared/api.ts';
import { el } from '../shared/dom.ts';
import { installedApps, type AppView } from './apps.ts';

type Listener = AppView['listeners'][number];
type Handoff = { ticket: string; nonce: string; proof: string };

/** How long another listener of the app may take to take its ticket before the opened one loads without it: its page
 *  then shows what that listener refuses, as before, rather than never opening. */
const SIBLING_MS = 5000;

/** The app's other owner listeners, which its page may embed: each is authorized when the app opens, as the one opened
 *  is, each with a ticket of its own that only it redeems. */
export function siblingListeners(app: AppView, opened: string): Listener[] {
  return app.listeners.filter((l) => l.audience === 'owner' && l.url !== null && l.name !== opened);
}

/** A ticket for the listener, once the listener has proven it is that app's, on that port. */
async function handoff(app: AppView, listener: Listener, origin: string): Promise<Handoff> {
  const answer = await api<Handoff>(
    '/api/apps/' + encodeURIComponent(app.id) + '/browser/' + encodeURIComponent(listener.name),
    {},
  );
  const response = await fetch(origin + '/.skalet/listener?nonce=' + encodeURIComponent(answer.nonce), {
    credentials: 'omit',
    redirect: 'error',
    referrerPolicy: 'no-referrer',
    signal: AbortSignal.timeout(5000),
  });
  if (!response.ok || !answer.proof || ((await response.json()) as { proof: string }).proof !== answer.proof)
    throw new Error('Listener unavailable');
  return answer;
}

/** Another listener takes its ticket in a hidden frame on its own origin, which says when it has (or couldn't). */
function redeem(origin: string, ticket: string): Promise<void> {
  if (!ticket) return Promise.resolve();
  return new Promise((resolve) => {
    const holder = el('iframe', { hidden: '', title: '', sandbox: 'allow-scripts allow-same-origin', referrerpolicy: 'no-referrer' });
    const finish = () => {
      window.removeEventListener('message', heard);
      clearTimeout(timer);
      holder.remove();
      resolve();
    };
    const heard = (event: MessageEvent) => {
      if (event.source === holder.contentWindow && event.origin === origin) finish();
    };
    const timer = setTimeout(finish, SIBLING_MS);
    window.addEventListener('message', heard);
    holder.src = origin + '/.skalet/open#' + new URLSearchParams({ ticket, tell: '1' }).toString();
    document.body.append(holder);
  });
}

async function authorizeSiblings(app: AppView, opened: string) {
  await Promise.all(
    siblingListeners(app, opened).map(async (listener) => {
      const origin = new URL(listener.url ?? '').origin;
      try {
        await redeem(origin, (await handoff(app, listener, origin)).ticket);
      } catch {
        // A listener that is down or can't prove itself gets no ticket; the opened one still opens.
      }
    }),
  );
}

export function appFrame(origin: string, address: string) {
  const app = installedApps().find((a) => a.listeners.some((l) => l.url && new URL(l.url).origin === origin));
  const listener = app?.listeners.find((l) => l.url && new URL(l.url).origin === origin && l.audience === 'owner');
  const name = 'skalet-' + crypto.randomUUID();
  const frame = el('iframe', {
    name,
    title: app?.name ?? 'App',
    class: 'workspace-frame',
    // A page opens tabs of its own, a provider's sign-in for its connection among them: unsandboxed, as a sign-in page
    // needs to be. The browser lets it do so only in answer to the person's click.
    sandbox: 'allow-scripts allow-forms allow-same-origin allow-downloads allow-modals allow-popups allow-popups-to-escape-sandbox',
    referrerpolicy: 'no-referrer',
  });
  if (!app || !listener) return frame;
  const destination = new URL(address);
  if (destination.origin !== origin) return frame;
  void handoff(app, listener, origin)
    .then(async ({ ticket }) => {
      if (!frame.isConnected) return;
      if (!ticket) {
        frame.src = destination.href;
        return;
      }
      await authorizeSiblings(app, listener.name);
      if (!frame.isConnected) return;
      frame.src =
        origin +
        '/.skalet/open#' +
        new URLSearchParams({ ticket, path: destination.pathname + destination.search + destination.hash }).toString();
    })
    .catch(() => {
      frame.title = 'App unavailable';
      frame.srcdoc =
        '<p>This app could not open. Reopen it from the App menu. For a remote workspace, reconnect SSH first.</p>';
    });
  return frame;
}

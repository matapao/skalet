// Who Skalet runs as, as the person decides it in the shell, and the owner's token on the way to Skalet's service
// (service.ts). Where no service answers, the shell asks once: set Skalet's own user up, which takes one command an
// administrator runs (the shell shows it, copies it, and goes on by itself once the service answers), or run Skalet as
// the person for now, a choice kept in the shell's profile and logged by Skalet at every start (--as-me). Attached to
// the service, the shell adds the owner's token to its requests to the service's own origins only.
import { clipboard, dialog, type Session } from 'electron';
import { launcherOrigin } from './routes.js';
import { OWNER_HEADER, ownerOrigin, ownerOrigins, setupCommand } from './service.js';

/** How long the shell waits for the service once it showed the command: an administrator's password, then the install. */
const SETUP_WAIT_MS = 15 * 60_000;
/** How often it looks for the service meanwhile. */
const SETUP_POLL_MS = 1000;
/** How often an address the token doesn't go to yet asks the service for its apps' owner fronts again: a new app's. */
const ORIGINS_REFRESH_MS = 2000;

export type Decision = 'own-user' | 'as-me' | 'quit';

const CHOICES = ["Set up Skalet's own user", 'Run Skalet as me for now', 'Quit'];

/** Asks the person how Skalet runs here, where no service answers. found says whether the service answers now. */
export async function chooseUser(binary: string, found: () => Promise<boolean>): Promise<Decision> {
  const first = await dialog.showMessageBox({
    type: 'question',
    message: 'How should Skalet run on this computer?',
    detail:
      'As its own user, Skalet keeps its apps and their agents apart from your files: a standard account with no ' +
      'login, which an administrator sets up once. As you, it starts now, with your own rights.',
    buttons: CHOICES,
    defaultId: 0,
    cancelId: 2,
    noLink: true,
  });
  if (first.response === 2) return 'quit';
  if (first.response === 1) return 'as-me';
  return setUp(binary, found);
}

/** Shows the one command that sets Skalet's own user up, copies it, and waits for the service to answer. */
async function setUp(binary: string, found: () => Promise<boolean>): Promise<Decision> {
  const command = setupCommand(process.platform, binary);
  const where = process.platform === 'win32' ? 'a terminal run as administrator' : 'Terminal (it asks your password)';
  for (;;) {
    const shown = await dialog.showMessageBox({
      type: 'info',
      message: "Set up Skalet's own user",
      detail: `Run this once in ${where}:\n\n${command}\n\nIt makes the user, starts Skalet as its service, and gives you the owner's token. This goes on by itself once Skalet answers.`,
      buttons: ['Copy the command', CHOICES[1] ?? '', CHOICES[2] ?? ''],
      defaultId: 0,
      cancelId: 2,
      noLink: true,
    });
    if (shown.response === 2) return 'quit';
    if (shown.response === 1) return 'as-me';
    await clipboard.writeText(command);
    const answered = new AbortController();
    const stop = new AbortController();
    const end = Date.now() + SETUP_WAIT_MS;
    void (async () => {
      while (!stop.signal.aborted && Date.now() < end) {
        if (await found()) {
          answered.abort();
          return;
        }
        await new Promise((resolve) => setTimeout(resolve, SETUP_POLL_MS));
      }
    })();
    const waiting = await dialog.showMessageBox({
      type: 'info',
      message: "Waiting for Skalet's own user…",
      detail: `The command is copied: paste it in ${where} and run it.`,
      buttons: ['Show the command again', CHOICES[1] ?? '', CHOICES[2] ?? ''],
      defaultId: 0,
      cancelId: 0,
      noLink: true,
      signal: answered.signal,
    });
    stop.abort();
    if (answered.signal.aborted) return 'own-user';
    if (waiting.response === 2) return 'quit';
    if (waiting.response === 1) return 'as-me';
  }
}

/** Says, in the shell, that Skalet runs as its own user here, and how it could run as the person instead. */
export async function tellOwnUser(binary: string) {
  const command = process.platform === 'win32' ? `"${binary}" system uninstall` : `sudo "${binary}" system uninstall`;
  await dialog.showMessageBox({
    type: 'info',
    message: 'Skalet runs as its own user on this computer',
    detail: `This app attaches to Skalet's service. To run Skalet as you instead, remove the service first:\n\n${command}`,
    buttons: ['OK'],
    noLink: true,
  });
}

/** Adds the owner's token to session's requests to the service's own origins (its launcher's and its apps' owner
 *  fronts', from /api/apps), and takes any such header off every other request. A page's script never sees it. */
export function sendOwnerToken(session: Session, launcher: string, token: string) {
  let origins = new Set([launcher]);
  let asked = 0;
  const refresh = async () => {
    asked = Date.now();
    try {
      const response = await fetch(launcher + '/api/apps', { headers: { [OWNER_HEADER]: token } });
      if (response.ok) origins = ownerOrigins(launcher, await response.json());
    } catch {
      // the service didn't answer: the origins known stay
    }
  };
  void refresh();
  session.webRequest.onBeforeSendHeaders({ urls: ['http://*/*'] }, (details, callback) => {
    const headers: Record<string, string> = {};
    for (const [name, value] of Object.entries(details.requestHeaders))
      if (name.toLowerCase() !== OWNER_HEADER) headers[name] = value;
    const send = () => {
      if (ownerOrigin(details.url, origins)) headers[OWNER_HEADER] = token;
      callback({ requestHeaders: headers });
    };
    const loopback = launcherOrigin(details.url) !== undefined;
    if (loopback && !ownerOrigin(details.url, origins) && Date.now() - asked > ORIGINS_REFRESH_MS)
      void refresh().then(send);
    else send();
  });
}

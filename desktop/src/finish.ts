// Finishing Skalet's install, as the person sees it in the shell: what the page says in each state, and the steps from
// [Install] to a Skalet the shell is attached to. The prompt itself is the system's (elevate.ts); the page (page.ts)
// and its window (finishing.ts) show the views this module makes. The words are about installing Skalet: the person
// never reads of users, services, terminals or administrators here. No Electron import, so its tests run on plain Node.
import type { Outcome } from './elevate.js';

/** Why the page asks: Skalet's first start here; a Skalet installed here, but not for this person; one whose install
 *  didn't finish (it can't prove it is the person's); or the person asked from the menu. */
export type Why = 'fresh' | 'not-yours' | 'unfinished' | 'menu';

export type Step = { label: string; done: boolean };

/** What the page shows. */
export type View =
  | { state: 'ask'; title: string; text: string; later: string }
  | { state: 'waiting'; title: string; text: string }
  | { state: 'progress'; title: string; steps: Step[] }
  | { state: 'failed'; title: string; reason: string; detail: string };

const TITLE = 'Finish installing Skalet';
const TEXT =
  'Skalet gives your apps a place of their own on this computer, away from your files. Finishing the install asks ' +
  'for your password once.';
const LATER = 'Skalet then runs with your own access, and you can finish installing any time from the Skalet menu.';
const UNINSTALL = 'Uninstall Skalet';

/** The page's first view: why it asks, then the same offer. */
export function askView(why: Why): Extract<View, { state: 'ask' }> {
  const first: Record<Why, string> = {
    fresh: TEXT,
    menu: TEXT,
    'not-yours': `Skalet is installed on this computer, but not for you yet. ${TEXT}`,
    unfinished: `Skalet on this computer needs to finish installing. ${TEXT}`,
  };
  return { state: 'ask', title: TITLE, text: first[why], later: LATER };
}

/** While the system's prompt is up: where the person goes on, installing or uninstalling. */
export function waitingView(platform: NodeJS.Platform, uninstalling = false): Extract<View, { state: 'waiting' }> {
  const text =
    platform === 'darwin' ? 'Finish in the Installer window.' : 'Confirm in the window that asks for your password.';
  return { state: 'waiting', title: uninstalling ? UNINSTALL : TITLE, text };
}

/** What the shell asks before it uninstalls Skalet, with the choice of deleting the apps' data too. */
export const UNINSTALL_QUESTION = {
  message: 'Uninstall Skalet?',
  detail:
    'Skalet stops, and the place it gave your apps on this computer is removed. You can install it again any time.',
  checkboxLabel: "Also delete the apps' data and sign-ins",
  buttons: ['Uninstall', 'Cancel'],
};

/** What the shell says once Skalet is uninstalled, before it quits. */
export function uninstalledMessage(platform: NodeJS.Platform): string {
  return platform === 'darwin'
    ? 'Skalet is uninstalled. You can move the app to the Trash.'
    : 'Skalet is uninstalled. You can delete the app now.';
}

const STEPS = ['Installing', 'Starting Skalet', 'Ready'];

/** The checklist, with the first done steps ticked. */
export function progressView(done: number): View {
  return { state: 'progress', title: TITLE, steps: STEPS.map((label, i) => ({ label, done: i < done })) };
}

export function failedView(reason: string, detail = ''): View {
  return { state: 'failed', title: TITLE, reason, detail };
}

/** How long Skalet may take to answer once the install is done: its first start makes its folders. */
const START_MS = 60_000;
/** How often the page looks for Skalet meanwhile. */
const POLL_MS = 500;

export type InstallDeps = {
  /** The system's prompt and Skalet's own install, until it ends (on macOS, once Installer's window is closed). */
  elevate: () => Promise<Outcome>;
  /** The boot of the Skalet that answers here now, if one does: an install starts it again, with a boot of its own. */
  boot: () => Promise<string | undefined>;
  /** Attaches the shell to the Skalet that answers, as its owner: whether it could. */
  attach: () => Promise<boolean>;
  show: (view: View) => void;
  wait?: (ms: number) => Promise<void>;
  now?: () => number;
  startMs?: number;
  pollMs?: number;
};

const pause = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

/** From [Install] to a Skalet the shell is attached to: true then; false with the failed view shown. A Skalet that
 *  answers with a new boot ends the wait for the prompt early: Installer may still show its summary. */
export async function runInstall(deps: InstallDeps, platform: NodeJS.Platform): Promise<boolean> {
  const wait = deps.wait ?? pause;
  const now = deps.now ?? Date.now;
  const poll = deps.pollMs ?? POLL_MS;
  const before = await deps.boot();
  const restarted = async () => {
    const boot = await deps.boot();
    return boot !== undefined && boot !== before;
  };
  deps.show(waitingView(platform));
  let outcome: Outcome | undefined;
  const ended = deps.elevate().then(
    (result) => (outcome = result),
    (error: unknown) =>
      (outcome = { kind: 'failed', reason: "Skalet couldn't finish installing.", detail: String(error) }),
  );
  let started = false;
  while (outcome === undefined && !started) {
    await Promise.race([ended, wait(poll)]);
    if (outcome === undefined) started = await restarted();
  }
  if (outcome !== undefined && outcome.kind !== 'done') {
    deps.show(failedView(outcome.reason, outcome.kind === 'failed' ? outcome.detail : ''));
    return false;
  }
  deps.show(progressView(1));
  const end = now() + (deps.startMs ?? START_MS);
  while (!started) {
    started = await restarted();
    if (started) break;
    if (now() > end) {
      deps.show(failedView("Skalet was installed, but it didn't start.", 'It gave no answer within a minute.'));
      return false;
    }
    await wait(poll);
  }
  deps.show(progressView(2));
  if (!(await deps.attach())) {
    deps.show(failedView("Skalet started, but this app couldn't open it as yours."));
    return false;
  }
  deps.show(progressView(3));
  return true;
}

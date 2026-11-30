// The shell's window that finishes Skalet's install (finish.ts's views, on finish-page.ts's page, shown by its preload,
// finish.cts), and uninstalling Skalet from the shell's menu: each with the system's own prompt (elevate.ts), and
// never a command for the person to type. The window is sandboxed like every other, and takes two answers from its
// page, install and not-now, from its own page alone.
import { execFile } from 'node:child_process';
import { mkdir, mkdtemp, open, rm, stat, writeFile } from 'node:fs/promises';
import { tmpdir, userInfo } from 'node:os';
import path from 'node:path';
import { app, BrowserWindow, dialog, ipcMain, nativeTheme, type IpcMainEvent } from 'electron';
import { elevate, requestFor, type Action, type ElevateDeps, type Outcome, type Ran, type Request } from './elevate.js';
import { finishAddress } from './finish-page.js';
import {
  askView,
  runInstall,
  uninstalledMessage,
  UNINSTALL_QUESTION,
  waitingView,
  type View,
  type Why,
} from './finish.js';
import { skaletVersion } from './update.js';

const PRELOAD = path.join(import.meta.dirname, 'finish.cjs');
/** The launcher's background (web/shared/base.css), so the window opens without a flash. */
const PAPER = { light: '#f7f8f6', dark: '#151918' };
/** How much of the setup log's end is read: its last lines say how the run ended. */
const LOG_BYTES = 64 << 10;
/** For the shell's own tests from a checkout only: the system's prompt, cancelled at once
 *  (SKALET_DESKTOP_TEST_ELEVATE=cancel), so the page's way through a refusal runs with no prompt. A packed app always
 *  shows the system's prompt, whatever the environment says. */
const TEST_ELEVATE = process.env.SKALET_DESKTOP_TEST_ELEVATE;
if (TEST_ELEVATE && app.isPackaged) console.error('Skalet: SKALET_DESKTOP_TEST_ELEVATE is for tests, and refused here');
const CANCELLED: Outcome = { kind: 'cancelled', reason: 'You cancelled the password prompt.' };

export type Answer = 'install' | 'not-now' | 'closed';

/** The page's window: it shows a view, and gives the person's answers one at a time. */
class FinishWindow {
  readonly #window: BrowserWindow;
  #view: View;
  #closed = false;
  #waiting: ((answer: Answer) => void) | undefined;

  constructor(view: View) {
    this.#view = view;
    this.#window = new BrowserWindow({
      width: 600,
      height: 420,
      resizable: false,
      maximizable: false,
      fullscreenable: false,
      autoHideMenuBar: true,
      title: 'Skalet',
      show: false,
      backgroundColor: nativeTheme.shouldUseDarkColors ? PAPER.dark : PAPER.light,
      webPreferences: {
        sandbox: true,
        contextIsolation: true,
        nodeIntegration: false,
        webviewTag: false,
        disableBlinkFeatures: 'WebBluetooth',
        preload: PRELOAD,
      },
    });
    const contents = this.#window.webContents;
    const answered = (event: IpcMainEvent, answer: unknown) => {
      if (event.sender === contents && (answer === 'install' || answer === 'not-now')) this.#answer(answer);
    };
    const ready = (event: IpcMainEvent) => {
      if (event.sender === contents) this.#send();
    };
    ipcMain.on('finish:answer', answered);
    ipcMain.on('finish:ready', ready);
    this.#window.once('ready-to-show', () => this.#window.show());
    this.#window.on('closed', () => {
      ipcMain.off('finish:answer', answered);
      ipcMain.off('finish:ready', ready);
      this.#closed = true;
      this.#answer('closed');
    });
    this.#window.loadURL(finishAddress()).catch(() => undefined);
  }

  #answer(answer: Answer) {
    const waiting = this.#waiting;
    this.#waiting = undefined;
    waiting?.(answer);
  }

  #send() {
    if (!this.#window.isDestroyed()) this.#window.webContents.send('finish:view', this.#view);
  }

  /** The person's next answer: a click on the page, or the window closed. A click while nothing waits is dropped. */
  next(): Promise<Answer> {
    if (this.#closed) return Promise.resolve('closed');
    return new Promise((resolve) => (this.#waiting = resolve));
  }

  show(view: View) {
    this.#view = view;
    this.#send();
  }

  close() {
    if (!this.#window.isDestroyed()) this.#window.destroy();
  }
}

/** How a program ended, from execFile's error: its exit code, or none for one that never ran. */
function exitCode(error: (Error & { code?: unknown }) | null): number | null {
  if (error === null) return 0;
  return typeof error.code === 'number' ? error.code : null;
}

/** The last bytes of a file, as text. */
async function tail(file: string, size: number): Promise<string> {
  const handle = await open(file, 'r');
  try {
    const length = Math.min(size, LOG_BYTES);
    const buffer = Buffer.alloc(length);
    await handle.read(buffer, 0, length, size - length);
    return buffer.toString('utf8');
  } finally {
    await handle.close();
  }
}

/** The runner's ways, on this computer. */
function elevateDeps(binary: string, version: string): ElevateDeps {
  return {
    platform: process.platform,
    env: process.env,
    binary,
    version,
    run: (file, args) =>
      new Promise<Ran>((resolve) => {
        execFile(file, [...args], { windowsHide: true, maxBuffer: 1 << 20 }, (error, stdout, stderr) =>
          resolve({
            code: exitCode(error),
            stdout,
            stderr: stderr || (error && exitCode(error) === null ? error.message : ''),
          }),
        );
      }),
    readLog: async (file) => {
      try {
        const info = await stat(file);
        return { text: await tail(file, info.size), changed: info.mtimeMs };
      } catch {
        return undefined;
      }
    },
    makeFolder: () => mkdtemp(path.join(tmpdir(), 'skalet-install-')),
    writeFile: async (file, text, mode) => {
      await mkdir(path.dirname(file), { recursive: true, mode: 0o700 });
      await writeFile(file, text, { mode });
    },
    remove: (folder) => rm(folder, { recursive: true, force: true }),
    now: Date.now,
  };
}

/** The person's request to install or uninstall Skalet: theirs, with the packed shell's Electron as Skalet's Node. */
export function personRequest(action: Action): Request {
  return requestFor(action, {
    platform: process.platform,
    username: userInfo().username,
    home: app.getPath('home'),
    env: process.env,
    ...(app.isPackaged ? { packed: process.execPath } : {}),
  });
}

/** Asked before the install from the menu stops the Skalet run as the person while its apps work. */
export async function askToStopApps(): Promise<boolean> {
  const answer = await dialog.showMessageBox({
    type: 'question',
    buttons: ['Stop Them', 'Cancel'],
    defaultId: 1,
    cancelId: 1,
    message: 'Apps are working. Stop them to finish installing Skalet?',
  });
  return answer.response === 0;
}

/** What finishing the install takes: why the page asks, what to run, and how the shell meets the Skalet it starts. */
export type InstallFlow = {
  why: Why;
  request: Request;
  binary: string;
  /** The boot of the Skalet that answers here now, if one does. */
  boot: () => Promise<string | undefined>;
  /** Attaches the shell to it, as its owner: whether it could. */
  attach: () => Promise<boolean>;
  /** Before the prompt: from the menu, the Skalet that runs as the person stops first; false keeps it, and the page. */
  beforeInstall?: () => Promise<boolean>;
};

/** Shows the page until Skalet is installed and attached to ('ready'), the person says Not now, or closes it. */
export async function finishInstall(flow: InstallFlow): Promise<Answer | 'ready'> {
  const version = await skaletVersion(flow.binary).catch(() => '0');
  const window = new FinishWindow(askView(flow.why));
  try {
    for (;;) {
      const answer = await window.next();
      if (answer !== 'install') return answer;
      if (flow.beforeInstall && !(await flow.beforeInstall())) continue;
      const deps = elevateDeps(flow.binary, version);
      const installed = await runInstall(
        {
          elevate: async () => (TEST_ELEVATE === 'cancel' && !app.isPackaged ? CANCELLED : elevate(deps, flow.request)),
          boot: flow.boot,
          attach: flow.attach,
          show: (view) => window.show(view),
        },
        process.platform,
      );
      if (installed) return 'ready';
    }
  } finally {
    window.close();
  }
}

/** Uninstalls Skalet, once the person says so, with the system's prompt: whether it is uninstalled. */
export async function uninstall(binary: string, request: Request): Promise<boolean> {
  const asked = await dialog.showMessageBox({
    type: 'question',
    ...UNINSTALL_QUESTION,
    defaultId: 1,
    cancelId: 1,
    noLink: true,
  });
  if (asked.response !== 0) return false;
  const version = await skaletVersion(binary).catch(() => '0');
  const window = new FinishWindow(waitingView(process.platform, true));
  let outcome: Outcome;
  try {
    outcome = await elevate(elevateDeps(binary, version), {
      ...request,
      action: 'uninstall',
      purge: asked.checkboxChecked,
    });
  } finally {
    window.close();
  }
  if (outcome.kind === 'done') {
    await dialog.showMessageBox({ type: 'info', message: uninstalledMessage(process.platform), buttons: ['OK'] });
    return true;
  }
  await dialog.showMessageBox({
    type: outcome.kind === 'failed' ? 'error' : 'info',
    message: outcome.reason,
    detail: outcome.kind === 'failed' ? outcome.detail : '',
    buttons: ['OK'],
    noLink: true,
  });
  return false;
}

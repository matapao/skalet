// The runtimes on this device, Claude Code and Codex: the programs that run, schedule and control agents for the apps
// that ask for them. Here the owner installs each with its maker's own installer, signs in to each once, on this device
// or from another one, and shows Skalet where a program is when it can't find it. The sign-ins stay in Skalet's account
// folder: this page sees each one's page and code, never a credential.
import { api } from '../shared/api.ts';
import { el, showError } from '../shared/dom.ts';
import { installStep, type InstallRun, type InstallStep } from './runtime-install.ts';

type SignIn = {
  elsewhere: boolean;
  state: 'waiting' | 'done' | 'failed';
  url: string | null;
  userCode: string | null;
  takesCode: boolean;
  error: string | null;
};
type Runtime = {
  id: string;
  name: string;
  program: string | null;
  chosen: boolean;
  version: string | null;
  signedIn: boolean | null;
  problem: string | null;
  install: string;
  maker: string;
  installable: boolean;
  elsewhere: boolean;
  signIn: SignIn | null;
  installRun: InstallRun | null;
};

/** How often a sign-in or an install under way is looked at again. */
const POLL_MS = 2000;
const polls = new Map<string, ReturnType<typeof setTimeout>>();

const path = (runtime: Runtime, rest = '') => '/api/runtimes/' + runtime.id + rest;

function summary(runtime: Runtime): HTMLElement {
  if (runtime.signedIn) return el('span', { class: 'pill yes' }, 'Signed in.');
  // Being installed, or simply not installed yet: a state, never a problem in red.
  if (runtime.installRun?.state === 'running') return el('span', { class: 'pill' }, 'Installing…');
  if (!runtime.program && runtime.installable) return el('span', { class: 'pill' }, 'Not installed.');
  if (runtime.problem) return el('span', { class: 'problem' }, runtime.problem);
  return el(
    'span',
    { class: 'pill' },
    runtime.signedIn === false ? 'Not signed in.' : 'Whether you are signed in is unknown.',
  );
}

function button(label: string, run: () => Promise<unknown>, kind = '') {
  const node = el('button', kind ? { class: kind } : {}, label);
  node.addEventListener('click', () => {
    node.disabled = true;
    run().catch((error: unknown) => {
      showError(error);
      node.disabled = false;
    });
  });
  return node;
}

/** The sign-in under way: its page, the code to enter there or the box for the code its page shows, and Cancel. */
function signInBox(runtime: Runtime, signIn: SignIn, show: (h: Runtime) => void): HTMLElement | null {
  if (signIn.state === 'failed') return el('p', { class: 'problem' }, signIn.error ?? "The sign-in didn't finish.");
  if (signIn.state !== 'waiting') return null;
  const box = el('div', { class: 'sign-in' });
  box.append(
    signIn.url
      ? el(
          'p',
          {},
          'Sign in on ',
          el('a', { href: signIn.url, target: '_blank', rel: 'noopener noreferrer' }, 'its page'),
          signIn.elsewhere ? ', from any device.' : '.',
        )
      : el('p', { class: 'muted' }, 'Waiting for its page…'),
  );
  if (signIn.userCode)
    box.append(el('p', {}, 'Enter this code there: ', el('code', { class: 'one-time' }, signIn.userCode)));
  if (signIn.takesCode) {
    const input = el('input', { type: 'text', id: 'code-' + runtime.id, autocomplete: 'off', spellcheck: 'false' });
    const send = el('button', { class: 'primary', type: 'submit' }, 'Send');
    const form = el(
      'form',
      { class: 'row' },
      el('label', { for: input.id }, 'If the page shows a code, paste it here:'),
      input,
      send,
    );
    form.addEventListener('submit', (event) => {
      event.preventDefault();
      send.disabled = true;
      api(path(runtime, '/sign-in/code'), { code: input.value }).then(
        () => poll(runtime.id, show, 300),
        (error: unknown) => {
          showError(error);
          send.disabled = false;
        },
      );
    });
    box.append(form);
  }
  box.append(button('Cancel', () => api<Runtime>(path(runtime, '/sign-in'), undefined, 'DELETE').then(show)));
  return box;
}

/** What the card shows of its maker's installer: the offer, a spinner while it runs, why it failed (with what the
 *  installer said folded away). */
function installBox(step: InstallStep): HTMLElement | null {
  const said = (text: string) => (text ? el('pre', { class: 'said' }, text) : null);
  switch (step.kind) {
    case 'offer':
      return el('p', { class: 'muted' }, step.note);
    case 'running':
      return el(
        'p',
        { class: 'working', role: 'status' },
        el('span', { class: 'spinner', 'aria-hidden': 'true' }),
        step.text,
      );
    case 'failed': {
      const box = el('div', { class: 'sign-in' }, el('p', { class: 'problem' }, step.error));
      if (step.said && step.said !== step.error)
        box.append(el('details', {}, el('summary', {}, 'Details'), said(step.said)));
      box.append(el('p', { class: 'muted' }, step.note));
      return box;
    }
    case 'done':
      return el('p', { class: 'muted' }, step.text);
    case 'none':
      return null;
  }
}

/** Where the program is: the owner shows Skalet its full path, or has Skalet look for it again. */
function where(runtime: Runtime, show: (h: Runtime) => void) {
  const input = el('input', {
    type: 'text',
    id: 'program-' + runtime.id,
    spellcheck: 'false',
    placeholder: '/full/path/to/' + runtime.id,
  });
  const use = el('button', { type: 'submit' }, 'Use');
  const form = el('form', { class: 'row' }, el('label', { for: input.id }, 'Its program:'), input, use);
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    use.disabled = true;
    api<Runtime>(path(runtime, '/program'), { program: input.value.trim() }, 'PUT').then(show, (error: unknown) => {
      showError(error);
      use.disabled = false;
    });
  });
  const details = el(
    'details',
    {},
    el('summary', {}, runtime.program ? 'Use another program' : 'Show Skalet where it is'),
    form,
  );
  if (runtime.chosen) {
    details.append(
      button('Look for it again', () => api<Runtime>(path(runtime, '/program'), { program: null }, 'PUT').then(show)),
    );
  }
  return details;
}

function row(runtime: Runtime, show: (h: Runtime) => void) {
  const name = el('div', { class: 'runtime-name' }, el('strong', {}, runtime.name), summary(runtime));
  const about = runtime.program ? el('p', { class: 'muted' }, (runtime.version ?? '') + ' · ' + runtime.program) : null;
  const buttons = el('div', { class: 'row' });
  const waiting = runtime.signIn?.state === 'waiting';
  const step = installStep(runtime);
  if (step.kind === 'offer' || step.kind === 'failed')
    buttons.append(button(step.label, () => api<Runtime>(path(runtime, '/install'), {}).then(show), 'primary'));
  if (runtime.program && runtime.version && !runtime.signedIn && !waiting) {
    const start = (elsewhere: boolean) => () => api<Runtime>(path(runtime, '/sign-in'), { elsewhere }).then(show);
    buttons.append(button('Sign in', start(false), 'primary'));
    if (runtime.elsewhere) buttons.append(button('Sign in from another device', start(true)));
  }
  if (!runtime.program && step.kind !== 'running') {
    buttons.append(
      el(
        'a',
        { href: runtime.install, target: '_blank', rel: 'noopener noreferrer', class: 'button' },
        step.kind === 'none' ? 'How to install' : 'How to install it yourself',
      ),
    );
  }
  const item = el('li', { id: 'runtime-' + runtime.id }, name, about, buttons.childElementCount ? buttons : null);
  const installing = installBox(step);
  if (installing) item.append(installing);
  const signIn = runtime.signIn && signInBox(runtime, runtime.signIn, show);
  if (signIn) item.append(signIn);
  if (step.kind !== 'running') item.append(where(runtime, show));
  return item;
}

/** Whether a runtime's sign-in or install is under way, which the card keeps looking at. */
const underWay = (runtime: Runtime) => runtime.signIn?.state === 'waiting' || runtime.installRun?.state === 'running';

/** Looks at a runtime again after a while, and keeps looking while its sign-in or install is under way. */
function poll(id: string, show: (h: Runtime) => void, after = POLL_MS) {
  clearTimeout(polls.get(id));
  polls.set(
    id,
    setTimeout(() => {
      api<Runtime>('/api/runtimes/' + id).then(show, showError);
    }, after),
  );
}

export async function renderRuntimes(box: HTMLElement) {
  const { runtimes } = await api<{ runtimes: Runtime[] }>('/api/runtimes');
  const show = (runtime: Runtime) => {
    document.getElementById('runtime-' + runtime.id)?.replaceWith(row(runtime, show));
    if (underWay(runtime)) poll(runtime.id, show);
  };
  box.replaceChildren(el('ul', { class: 'runtimes' }, ...runtimes.map((runtime) => row(runtime, show))));
  for (const runtime of runtimes) if (underWay(runtime)) poll(runtime.id, show);
}

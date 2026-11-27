// The harnesses on this device, Claude Code and Codex: the programs that run, schedule and control agents for the apps
// that ask for them. Here the owner signs in to each once, on this device or from another one, and shows Skalet where
// a program is when it can't find it. The sign-ins stay in Skalet's account folder: this page sees each one's page and
// code, never a credential.
import { api } from '../shared/api.ts';
import { el, showError } from '../shared/dom.ts';

type SignIn = {
  elsewhere: boolean;
  state: 'waiting' | 'done' | 'failed';
  url: string | null;
  userCode: string | null;
  takesCode: boolean;
  error: string | null;
};
type Harness = {
  id: string;
  name: string;
  program: string | null;
  chosen: boolean;
  version: string | null;
  signedIn: boolean | null;
  problem: string | null;
  install: string;
  elsewhere: boolean;
  signIn: SignIn | null;
};

/** How often a sign-in under way is looked at again. */
const POLL_MS = 2000;
const polls = new Map<string, ReturnType<typeof setTimeout>>();

const path = (harness: Harness, rest = '') => '/api/harnesses/' + harness.id + rest;

function summary(harness: Harness): HTMLElement {
  if (harness.signedIn) return el('span', { class: 'pill yes' }, 'Signed in.');
  if (harness.problem) return el('span', { class: 'problem' }, harness.problem);
  return el(
    'span',
    { class: 'pill' },
    harness.signedIn === false ? 'Not signed in.' : 'Whether you are signed in is unknown.',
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
function signInBox(harness: Harness, signIn: SignIn, show: (h: Harness) => void): HTMLElement | null {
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
    const input = el('input', { type: 'text', id: 'code-' + harness.id, autocomplete: 'off', spellcheck: 'false' });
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
      api(path(harness, '/sign-in/code'), { code: input.value }).then(
        () => poll(harness.id, show, 300),
        (error: unknown) => {
          showError(error);
          send.disabled = false;
        },
      );
    });
    box.append(form);
  }
  box.append(button('Cancel', () => api<Harness>(path(harness, '/sign-in'), undefined, 'DELETE').then(show)));
  return box;
}

/** Where the program is: the owner shows Skalet its full path, or has Skalet look for it again. */
function where(harness: Harness, show: (h: Harness) => void) {
  const input = el('input', {
    type: 'text',
    id: 'program-' + harness.id,
    spellcheck: 'false',
    placeholder: '/full/path/to/' + harness.id,
  });
  const use = el('button', { type: 'submit' }, 'Use');
  const form = el('form', { class: 'row' }, el('label', { for: input.id }, 'Its program:'), input, use);
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    use.disabled = true;
    api<Harness>(path(harness, '/program'), { program: input.value.trim() }, 'PUT').then(show, (error: unknown) => {
      showError(error);
      use.disabled = false;
    });
  });
  const details = el(
    'details',
    {},
    el('summary', {}, harness.program ? 'Use another program' : 'Show Skalet where it is'),
    form,
  );
  if (harness.chosen) {
    details.append(
      button('Look for it again', () => api<Harness>(path(harness, '/program'), { program: null }, 'PUT').then(show)),
    );
  }
  return details;
}

function row(harness: Harness, show: (h: Harness) => void) {
  const name = el('div', { class: 'harness-name' }, el('strong', {}, harness.name), summary(harness));
  const about = harness.program ? el('p', { class: 'muted' }, (harness.version ?? '') + ' · ' + harness.program) : null;
  const buttons = el('div', { class: 'row' });
  const waiting = harness.signIn?.state === 'waiting';
  if (harness.program && harness.version && !harness.signedIn && !waiting) {
    const start = (elsewhere: boolean) => () => api<Harness>(path(harness, '/sign-in'), { elsewhere }).then(show);
    buttons.append(button('Sign in', start(false), 'primary'));
    if (harness.elsewhere) buttons.append(button('Sign in from another device', start(true)));
  }
  if (!harness.program) {
    buttons.append(
      el(
        'a',
        { href: harness.install, target: '_blank', rel: 'noopener noreferrer', class: 'button' },
        'How to install',
      ),
    );
  }
  const item = el('li', { id: 'harness-' + harness.id }, name, about, buttons.childElementCount ? buttons : null);
  const signIn = harness.signIn && signInBox(harness, harness.signIn, show);
  if (signIn) item.append(signIn);
  item.append(where(harness, show));
  return item;
}

/** Looks at a harness again after a while, and keeps looking while its sign-in is under way. */
function poll(id: string, show: (h: Harness) => void, after = POLL_MS) {
  clearTimeout(polls.get(id));
  polls.set(
    id,
    setTimeout(() => {
      api<Harness>('/api/harnesses/' + id).then(show, showError);
    }, after),
  );
}

export async function renderHarnesses(box: HTMLElement) {
  const { harnesses } = await api<{ harnesses: Harness[] }>('/api/harnesses');
  const show = (harness: Harness) => {
    document.getElementById('harness-' + harness.id)?.replaceWith(row(harness, show));
    if (harness.signIn?.state === 'waiting') poll(harness.id, show);
  };
  box.replaceChildren(el('ul', { class: 'harnesses' }, ...harnesses.map((harness) => row(harness, show))));
  for (const harness of harnesses) if (harness.signIn?.state === 'waiting') poll(harness.id, show);
}

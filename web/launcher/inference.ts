// The Inference settings: the endpoints the owner adds for the runtimes' models (a server on this computer or its
// network, or a company's gateway), each checked when added or checked again, never by itself; the guides to common
// servers' addresses; and, for each app, which of the endpoints' models each runtime it asks for may use, with its
// default. Claude Code on a model that isn't Claude says it isn't supported by Anthropic, and runs. A key is sent once
// and never shown again: it can be replaced or removed.
import { api } from '../shared/api.ts';
import { el, showError } from '../shared/dom.ts';
import {
  appBody,
  choiceKey,
  GUIDES,
  NOT_SUPPORTED,
  optionsFor,
  RUNTIME_NAMES,
  serves,
  SIZES,
  type Endpoint,
  type Given,
  type RuntimeId,
} from './inference-choices.ts';

type App = {
  id: string;
  name: string;
  runtimes: Partial<Record<RuntimeId, { allowed: Given[]; default: Given | null }>>;
};
type View = { endpoints: Endpoint[]; apps: App[] };

const path = (e: Endpoint, rest = '') => '/api/inference/endpoints/' + e.id + rest;

function button(label: string, run: () => Promise<unknown>) {
  const node = el('button', { type: 'button' }, label);
  node.addEventListener('click', () => {
    node.disabled = true;
    run()
      .catch(showError)
      .finally(() => {
        node.disabled = false;
      });
  });
  return node;
}

function endpointItem(e: Endpoint, again: () => Promise<void>): HTMLElement {
  const key = el('input', { type: 'password', placeholder: 'A new key', autocomplete: 'off', 'aria-label': 'Its key' });
  const models = e.models.length === 1 ? '1 model' : `${e.models.length} models`;
  return el(
    'li',
    {},
    el(
      'div',
      { class: 'runtime-name' },
      el('strong', {}, e.name),
      el('span', { class: 'pill' }, models),
      e.key ? el('span', { class: 'pill' }, 'With a key') : null,
    ),
    el('p', { class: 'muted' }, e.url),
    el('p', {}, serves(e.formats)),
    e.problem ? el('p', { class: 'problem' }, e.problem) : null,
    el(
      'div',
      { class: 'endpoint-actions' },
      button('Check again', () => api(path(e, '/check'), {}).then(again)),
      key,
      button(e.key ? 'Replace the key' : 'Give it a key', async () => {
        if (!key.value) return;
        await api(path(e), { key: key.value }, 'PUT');
        await again();
      }),
      e.key ? button('Remove the key', () => api(path(e), { key: '' }, 'PUT').then(again)) : null,
      button('Remove', async () => {
        if (!confirm(`Remove ${e.name}? Apps whose runtimes use its models go back to their own.`)) return;
        await api(path(e), undefined, 'DELETE');
        await again();
      }),
    ),
  );
}

function addForm(again: () => Promise<void>): HTMLElement {
  const name = el('input', {
    type: 'text',
    id: 'endpoint-name',
    placeholder: 'Ollama on this computer',
    autocomplete: 'off',
  });
  const url = el('input', {
    type: 'text',
    id: 'endpoint-url',
    placeholder: 'http://127.0.0.1:11434',
    autocomplete: 'off',
    spellcheck: 'false',
  });
  const key = el('input', {
    type: 'password',
    id: 'endpoint-key',
    placeholder: 'Only if it takes one',
    autocomplete: 'off',
  });
  const form = el(
    'form',
    { class: 'endpoint-form' },
    el('label', { for: 'endpoint-name' }, 'Name'),
    name,
    el('label', { for: 'endpoint-url' }, 'Address'),
    url,
    el('label', { for: 'endpoint-key' }, 'Key'),
    key,
    el('button', { type: 'submit' }, 'Add the endpoint'),
  );
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    const body = { name: name.value.trim(), url: url.value.trim(), ...(key.value ? { key: key.value } : {}) };
    api('/api/inference/endpoints', body).then(again).catch(showError);
  });
  return form;
}

function guides(): HTMLElement {
  return el(
    'details',
    {},
    el('summary', {}, 'Addresses of common servers'),
    el(
      'p',
      { class: 'muted' },
      'Skalet installs none of these and looks for none: add the one you run by its address.',
    ),
    el(
      'ul',
      { class: 'guides' },
      ...GUIDES.map((g) =>
        el(
          'li',
          {},
          el('strong', {}, g.name),
          ' · ',
          el('code', {}, g.address),
          el('p', { class: 'muted' }, `${g.serves}. ${g.notes}`),
        ),
      ),
    ),
    el('p', { class: 'muted' }, SIZES),
  );
}

/** One runtime of an app: its allowed models as boxes, its default as a choice of them or its own. */
function runtimeChoices(runtime: RuntimeId, endpoints: Endpoint[], now: { allowed: Given[]; default: Given | null }) {
  const options = optionsFor(runtime, endpoints);
  const chosen = new Set(now.allowed.map((g) => choiceKey({ endpoint: g.provider, model: g.model })));
  const own =
    runtime === 'claude-code' ? 'Its own: Claude, through its sign-in' : 'Its own: OpenAI, through its sign-in';
  const fallback = el(
    'select',
    { 'aria-label': `${RUNTIME_NAMES[runtime]}'s default` },
    el('option', { value: '' }, own),
  );
  const boxes = options.map((o) => {
    const box = el('input', { type: 'checkbox', value: choiceKey(o) });
    box.checked = chosen.has(choiceKey(o));
    const option = el('option', { value: choiceKey(o) }, `${o.model} · ${o.endpointName}`);
    if (now.default && choiceKey({ endpoint: now.default.provider, model: now.default.model }) === choiceKey(o))
      option.selected = true;
    fallback.append(option);
    return {
      choice: { endpoint: o.endpoint, model: o.model },
      box,
      node: el(
        'label',
        { class: 'choice' },
        box,
        ` ${o.model} · ${o.endpointName}`,
        o.supported ? null : el('span', { class: 'pill' }, NOT_SUPPORTED),
      ),
    };
  });
  const read = () => {
    const allowed = boxes.filter((b) => b.box.checked).map((b) => b.choice);
    const picked = boxes.find((b) => choiceKey(b.choice) === fallback.value)?.choice ?? null;
    return { allowed, default: picked };
  };
  const node = el(
    'fieldset',
    {},
    el('legend', {}, RUNTIME_NAMES[runtime]),
    options.length ? null : el('p', { class: 'muted' }, `No endpoint serves ${RUNTIME_NAMES[runtime]} yet.`),
    ...boxes.map((b) => b.node),
    options.length ? el('label', {}, 'Default ', fallback) : null,
  );
  return { node, read };
}

function appItem(app: App, endpoints: Endpoint[], again: () => Promise<void>): HTMLElement {
  const runtimes = (Object.entries(app.runtimes) as [RuntimeId, { allowed: Given[]; default: Given | null }][]).map(
    ([runtime, now]) => ({ runtime, ...runtimeChoices(runtime, endpoints, now) }),
  );
  return el(
    'li',
    {},
    el('strong', {}, app.name),
    ...runtimes.map((r) => r.node),
    button('Save', async () => {
      const picked = Object.fromEntries(runtimes.map((r) => [r.runtime, r.read()]));
      await api('/api/inference/apps/' + app.id, appBody(picked), 'PUT');
      await again();
    }),
  );
}

/** Draws the Inference settings into container, and again after each change. */
export async function renderInference(container: HTMLElement): Promise<void> {
  const again = () => renderInference(container).catch(showError);
  const view = await api<View>('/api/inference');
  container.replaceChildren(
    el(
      'p',
      { class: 'muted' },
      'Endpoints for the runtimes’ models besides Claude and OpenAI through their own sign-ins: ' +
        'a server on this computer or its network, or a company’s gateway. Claude Code speaks Anthropic Messages, Codex ' +
        'OpenAI Responses.',
    ),
    view.endpoints.length
      ? el('ul', { class: 'runtimes' }, ...view.endpoints.map((e) => endpointItem(e, again)))
      : el('p', { class: 'muted' }, 'No endpoint yet.'),
    addForm(again),
    guides(),
    view.apps.length
      ? el('ul', { class: 'runtimes' }, ...view.apps.map((a) => appItem(a, view.endpoints, again)))
      : el('p', { class: 'muted' }, 'No app asks for a runtime yet.'),
  );
}

import { api } from '../shared/api.ts';
import { el } from '../shared/dom.ts';
import { fragment } from './fragments.ts';

/** The most an api connector's description may be, as Skalet's gateway takes it (gateway.MaxDescription). */
const DESCRIPTION_MAX = 256 * 1024;

/** An api connector's description, from the owner's text: JSON, or a message that says it isn't. */
export function readDescription(text: string): unknown {
  if (text.length > DESCRIPTION_MAX) throw new Error('The description is larger than 256 KiB.');
  try {
    return JSON.parse(text);
  } catch {
    throw new Error('The description is not JSON.');
  }
}

/** The values an inputs form sends: every plain input, set or emptied, and a secret one only when the owner typed it,
 *  which the form then forgets. A secret not typed keeps the value Skalet holds. */
export function inputValues(form: HTMLFormElement): Record<string, string> {
  const values: Record<string, string> = {};
  for (const input of form.querySelectorAll<HTMLInputElement>('input[name]')) {
    const secret = input.hasAttribute('data-secret');
    if (secret && !input.value) continue;
    values[input.name] = secret ? input.value : input.value.trim();
    if (secret) input.value = '';
  }
  return values;
}

/** What an MCP connection's own-client form sends: its client ID and redirect host, and its secret only when the owner
 *  typed it, which the form then forgets. A secret not typed keeps the one Skalet holds for the same client. */
export function clientValues(form: HTMLFormElement): Record<string, string> {
  const field = (name: string) => form.elements.namedItem(name) as HTMLInputElement | HTMLSelectElement;
  const values: Record<string, string> = {
    clientId: field('clientId').value.trim(),
    redirectHost: field('redirectHost').value,
  };
  const secret = field('clientSecret');
  if (secret.value) values.clientSecret = secret.value;
  secret.value = '';
  return values;
}

/** Shows the add form's fields of the kind chosen: an endpoint's, or an api connector's description. */
export function showKind(form: HTMLFormElement, kind: string) {
  for (const label of form.querySelectorAll<HTMLElement>('[data-kind]')) {
    const on = (label.dataset.kind === 'api') === (kind === 'api');
    label.hidden = !on;
    for (const control of label.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>('input, textarea'))
      control.disabled = !on;
  }
}

export function connectors(panel: ParentNode) {
  const list = panel.querySelector<HTMLElement>('[data-connectors]')!;
  const status = panel.querySelector<HTMLElement>('[data-connector-status]')!;
  const form = panel.querySelector<HTMLFormElement>('[data-discover]')!;
  const kind = form.elements.namedItem('kind') as HTMLSelectElement;
  const refresh = async () => list.replaceChildren((await fragment('/api/connectors')).content);
  const run = async (button: HTMLButtonElement, action: () => Promise<void>) => {
    button.disabled = true;
    try {
      await action();
      await refresh();
    } catch (err) {
      status.textContent = err instanceof Error ? err.message : 'Connector unavailable.';
    } finally {
      button.disabled = false;
    }
  };
  const path = (row: HTMLElement) => '/api/connectors/' + encodeURIComponent(row.dataset.id!);
  list.onclick = (event) => {
    const button = event.target;
    if (!(button instanceof HTMLButtonElement)) return;
    const row = button.closest<HTMLElement>('[data-revision]');
    if (!row) return;
    if (button.hasAttribute('data-sign-in')) {
      // The provider's page opens from a link the owner follows; Settings show the sign-in once they come back.
      void run(button, async () => {
        const { url } = await api<{ url: string }>(path(row) + '/sign-in', { revision: row.dataset.revision });
        if (!['https:', 'http:'].includes(new URL(url).protocol)) throw new Error('Skalet sent no page to sign in on.');
        status.replaceChildren(
          'Sign in on ',
          el('a', { href: url, target: '_blank', rel: 'noopener noreferrer' }, 'its page'),
          ', then come back here.',
        );
        window.addEventListener('focus', () => void refresh().catch(() => undefined), { once: true });
      });
      return;
    }
    if (button.dataset.action)
      void run(button, () => api(path(row), { action: button.dataset.action, revision: row.dataset.revision }));
  };
  // The owner's rule for one tool: ask holds every call of it for them, in the Door; off offers it to no one.
  list.onchange = (event) => {
    const select = event.target;
    if (!(select instanceof HTMLSelectElement) || !select.dataset.tool) return;
    const row = select.closest<HTMLElement>('[data-revision]');
    if (!row) return;
    select.disabled = true;
    void api(path(row) + '/rules', {
      revision: row.dataset.revision,
      tool: select.dataset.tool,
      rule: select.value,
    })
      .then(refresh)
      .catch((err: unknown) => {
        status.textContent = err instanceof Error ? err.message : 'The rule was not saved.';
        select.disabled = false;
      });
  };
  // An api connector's inputs, or an MCP connection's own client: a secret is sent once, and never shown again.
  list.onsubmit = (event) => {
    const inputs = event.target;
    if (!(inputs instanceof HTMLFormElement)) return;
    const client = inputs.hasAttribute('data-client');
    if (!client && !inputs.hasAttribute('data-inputs')) return;
    event.preventDefault();
    const row = inputs.closest<HTMLElement>('[data-revision]')!;
    const body = client
      ? { revision: row.dataset.revision, ...clientValues(inputs) }
      : { revision: row.dataset.revision, values: inputValues(inputs) };
    status.textContent = 'Saving…';
    void run(inputs.querySelector('button')!, async () => {
      await api(path(row) + (client ? '/client' : '/inputs'), body);
      status.textContent = 'Saved.';
    });
  };
  kind.onchange = () => showKind(form, kind.value);
  showKind(form, kind.value);
  form.onsubmit = (event) => {
    event.preventDefault();
    const data = new FormData(form);
    const button = form.querySelector('button')!;
    if (kind.value === 'api') {
      const file = (form.elements.namedItem('file') as HTMLInputElement).files?.[0];
      status.textContent = 'Reading the description…';
      void run(button, async () => {
        if (file && file.size > DESCRIPTION_MAX) throw new Error('The description is larger than 256 KiB.');
        const description = readDescription(file ? await file.text() : String(data.get('api') ?? ''));
        await api('/api/connectors', { id: data.get('id'), kind: 'api', api: description });
        status.textContent = 'Fill in its inputs, review its tools and turn on the connection.';
        form.reset();
        showKind(form, kind.value);
      });
      return;
    }
    const secret = form.elements.namedItem('bearer') as HTMLInputElement;
    secret.value = '';
    if (!data.get('bearer')) data.delete('bearer');
    status.textContent = 'Discovering tools…';
    void run(button, async () => {
      await api('/api/connectors', Object.fromEntries(data));
      status.textContent = 'Review the tools and turn on the connector.';
      form.reset();
    });
  };
}

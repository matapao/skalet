// The door: what guests on the network see. It lists the apps they may open.
import { api } from '../shared/api.ts';
import { byId, el, showError } from '../shared/dom.ts';

type Listing = { name: string; apps: { id: string; name: string; url: string }[] };

async function start() {
  const listing = await api<Listing>('/api/door');
  byId('name').textContent = listing.name;
  document.title = listing.name;
  const apps = listing.apps.length
    ? el(
        'ul',
        { class: 'apps' },
        ...listing.apps.map((app) =>
          el(
            'li',
            {},
            el('span', { class: 'icon', 'aria-hidden': 'true' }, app.name.slice(0, 1).toUpperCase()),
            el('a', { href: app.url }, app.name),
            el('span'),
          ),
        ),
      )
    : el('p', { class: 'muted' }, 'No apps are open to guests here yet.');
  byId('apps').replaceChildren(apps);
}

start().catch(showError);

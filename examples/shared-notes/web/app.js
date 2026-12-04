// Shared notes: a list everyone in a space adds to, with the Spaces client every front serves at /.skalet/spaces.js.
// The owner's page opens a space for guests and shows its link and code; a guest's page joins from the link. Each
// participant's value in shared-state-v1 is its own notes, { notes: [...] }, and the page shows everyone's, by
// member, in the order they joined. Without a space the page has one of its own, and the notes stay in it. (The
// manifest turns the binary lane on as well, which the notes don't use: Skalet's contract tests run on this app.)
import { spaces } from '/.skalet/spaces.js';

const $ = (id) => document.getElementById(id);
const MAX_NOTES = 20; // shared-state-v1 keeps each value within 4,096 characters

let space = null;

function say(text) {
  $('status').textContent = text;
}

function problem(error) {
  $('problem').textContent = error ? (error.message ?? String(error)) : '';
}

/** The notes of a member, from the state. */
function notesOf(state, id) {
  const value = state?.[id];
  return Array.isArray(value?.notes) ? value.notes.filter((note) => typeof note === 'string') : [];
}

function render() {
  const members = space.members;
  $('members').replaceChildren(
    ...members.map((m) => {
      const item = document.createElement('li');
      item.textContent = m.name + (m.role === 'observer' ? ' (watching)' : '') + (m.away ? ' (away)' : '');
      item.className = m.away ? 'away' : '';
      return item;
    }),
  );
  const names = new Map(members.map((m) => [m.id, m.name]));
  const sections = [];
  for (const id of Object.keys(space.state ?? {})) {
    const heading = document.createElement('h2');
    heading.textContent = names.get(id) ?? 'Someone who left';
    const list = document.createElement('ul');
    for (const note of notesOf(space.state, id)) {
      const item = document.createElement('li');
      item.textContent = note;
      list.append(item);
    }
    sections.push(heading, list);
  }
  $('notes').replaceChildren(...sections);
}

async function enter(options) {
  space = await spaces.join({ rules: 'shared-state-v1', ...options });
  say(
    space.local
      ? 'Notes on this page only: open a space to share them.'
      : 'In the space, as ' + space.member.name + '.',
  );
  space.on('state', render);
  space.on('members', render);
  space.on('rejected', (rejection) => problem(new Error(rejection.message)));
  space.on('status', (status) => {
    if (status === 'reconnecting') say('The link dropped; joining again…');
    if (status === 'connected') say('In the space, as ' + space.member.name + '.');
  });
  space.on('closed', (closed) => {
    say('The space ended: ' + closed.message);
    $('add').hidden = true;
  });
  $('add').hidden = space.member.role !== 'participant';
  render();
}

$('add').addEventListener('submit', (event) => {
  event.preventDefault();
  const text = $('note').value.trim();
  if (!text || !space) return;
  const mine = notesOf(space.state, space.member.id);
  space.act({ notes: [...mine, text].slice(-MAX_NOTES) });
  $('note').value = '';
  problem(null);
});

/** The owner's page opens a space for guests, shows how to reach it, and joins it: an owner's page reaches them all. */
async function share() {
  const opened = await spaces.open({ rules: 'shared-state-v1', listener: 'guests', code: true });
  $('link').value = opened.link;
  $('code').textContent = opened.code ? 'Code ' + opened.code : '';
  $('share').hidden = false;
  $('open').hidden = true;
  await space?.leave();
  await enter({ link: opened.link, name: 'Owner' });
}

$('open').addEventListener('click', () => {
  share().catch(problem);
});

$('join').addEventListener('submit', (event) => {
  event.preventDefault();
  $('join').hidden = true;
  enter({ name: $('name').value.trim() || 'Guest' }).catch((error) => {
    problem(error);
    $('join').hidden = false;
  });
});

if (location.hash.includes('skalet.space=')) {
  say('You have a link to a space.');
  $('join').hidden = false;
} else {
  const info = await (await fetch('/.skalet/app.json')).json();
  const owner = Object.values(info.listeners ?? {}).some((listener) => listener.audience === 'owner');
  $('open').hidden = !owner;
  await enter({ name: 'Me' });
}

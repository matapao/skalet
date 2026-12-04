// The sidebar's suggestions on a stand-in fetch: what is in front, again for it when they change, and the latest asked
// for, whatever order the answers come in; each with its one click, and its ×.
import assert from '../testing/assert.ts';
import { test } from '../testing/runner.ts';
import { showSuggestions, suggestionsBox } from './suggestions.ts';

type Said = { id: string; text: string; action?: { label: string; method: string; path: string; body: unknown } };

const answer = (...suggestions: Said[]) =>
  new Response(JSON.stringify({ suggestions }), { status: 200, headers: { 'content-type': 'application/json' } });
const said = (text: string): Said => ({ id: 'order-test:' + text, text });
const none = () => undefined;

test('the sidebar suggests for what is in front, again when that changes, and for the latest asked', async (t) => {
  const asked: string[] = [];
  let answerNotes: () => void = none;
  t.mock.method(globalThis, 'fetch', (path: string) => {
    asked.push(path);
    if (path !== '/api/suggestions?app=notes') return Promise.resolve(answer(said('Skalet suggests')));
    return new Promise<Response>((resolve) => {
      answerNotes = () => resolve(answer(said('Notes suggests')));
    });
  });
  const slow = showSuggestions(none, 'notes');
  await showSuggestions(none, '');
  answerNotes();
  await slow;
  assert.equal(suggestionsBox.textContent, 'Skalet suggests×', 'an answer that comes after a later one is dropped');
  const notes = showSuggestions(none, 'notes');
  answerNotes();
  await notes;
  const again = showSuggestions(none);
  answerNotes();
  await again;
  assert.equal(suggestionsBox.textContent, 'Notes suggests×');
  assert.ok(!suggestionsBox.hidden);
  await showSuggestions(none, '');
  assert.deepEqual(asked, [
    '/api/suggestions?app=notes',
    '/api/suggestions',
    '/api/suggestions?app=notes',
    '/api/suggestions?app=notes',
    '/api/suggestions',
  ]);
});

test("a suggestion's one click calls Skalet and it goes; × puts one aside; with none left, none shows", async (t) => {
  const lan: Said = {
    id: 'click-test:lan',
    text: 'Guests can reach no app.',
    action: { label: 'Turn the LAN on', method: 'POST', path: '/api/network', body: { lan: true } },
  };
  const later: Said = { id: 'click-test:later', text: 'An app has a problem.' };
  const called: string[] = [];
  t.mock.method(globalThis, 'fetch', (path: string, init: RequestInit = {}) => {
    if (path === '/api/suggestions') return Promise.resolve(answer(lan, later));
    called.push(`${init.method ?? 'GET'} ${path} ${String(init.body)}`);
    return Promise.resolve(answer());
  });
  let changes = 0;
  const changed = () => void changes++;
  await showSuggestions(changed, '');
  const click = (label: string) => {
    const buttons = [...suggestionsBox.querySelectorAll('button')];
    buttons.find((b) => (b.getAttribute('aria-label') ?? b.textContent) === label)?.click();
  };
  click('Turn the LAN on');
  for (let tries = 0; changes === 0 && tries < 100; tries++) await new Promise((resolve) => setTimeout(resolve, 10));
  assert.deepEqual(called, ['POST /api/network {"lan":true}']);
  assert.equal(changes, 1, 'what the click changed is drawn again');
  await showSuggestions(changed);
  assert.equal(suggestionsBox.textContent, 'An app has a problem.×', 'the one clicked is not suggested again');
  click('Put this suggestion aside');
  assert.ok(suggestionsBox.hidden);
  await showSuggestions(changed);
  assert.ok(suggestionsBox.hidden && suggestionsBox.childElementCount === 0, 'the one put aside stays aside');
});

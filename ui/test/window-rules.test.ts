// What the window works out before it draws, checked in Node, where coverage is measured (the Chromium tests see it
// only as drawn): the days a calendar shows and where the host's notes and bands go on them, the parts a shell leaves
// out and the breakpoints it says, and the window's events a surface's buttons and blocks become. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import { nothing, type TemplateResult } from 'lit';
import type { WindowEvent } from '../src/index.js';
import {
  agendaDays,
  bandStrips,
  carries,
  dayBands,
  dayCarries,
  weekDays,
} from '../src/renderer/blocks/calendar-week.js';
import { BLOCK_ACTION } from '../src/renderer/dom.js';
import { breakpointsOf, chromeCss } from '../src/renderer/shell-chrome.js';
import { actionEvent, blockEvent, routeBlockActions, stopBlockActions } from '../src/renderer/surface-events.js';

/** What lit would draw: the values of a template's parts, in their order. */
const parts = (t: unknown) => (t as TemplateResult).values;
const week = (from: string) =>
  Array.from({ length: 7 }, (_, i) =>
    new Date(Date.parse(`${from}T00:00:00Z`) + i * 86_400_000).toISOString().slice(0, 10),
  );

test("a calendar shows its events' days, or a week from the first where the host says something of its days", () => {
  const on = ['2030-03-07', '2030-03-04', '2030-03-07'];
  const props = {
    locale: 'en-GB',
    timeZone: 'UTC',
    days: {
      '2030-03-02': { label: 'Rigging' },
      '2030-03-06': { label: 'Day off', lines: ['Gate B', 'From 07:00'], level: 'critical' },
      '2030-03-08': { level: 'warning' },
    },
    bands: [{ level: 'warning!', title: 'Road closed', days: ['2030-03-05', '2030-03-06', '2030-03-07'] }],
  };
  assert.equal(carries({}), false);
  assert.equal(carries({ days: [], bands: [{ level: 'notice' }] }), false, 'a list of days, or a band without days');
  assert.deepEqual(weekDays({}, on), ['2030-03-04', '2030-03-07'], 'without notes or bands, the days with events');
  assert.equal(
    weekDays(
      {},
      Array.from({ length: 9 }, (_, i) => `2030-03-1${i}`),
    ).length,
    7,
    'at most a week',
  );
  assert.equal(carries(props), true);
  assert.deepEqual(weekDays(props, on), week('2030-03-04'), "a week from the first event's day");
  assert.deepEqual(weekDays(props, []), week('2030-03-02'), 'or from the first day the host says something of');
  assert.deepEqual(weekDays({ bands: [{ level: 'notice', days: [] }] }, []), []);
  assert.deepEqual(agendaDays(props, on), ['2030-03-02', '2030-03-04', '2030-03-06', '2030-03-07', '2030-03-08']);

  assert.equal(dayCarries(props, '2030-03-05'), nothing, 'a day the host says nothing of');
  assert.equal(dayCarries(props, '2030-03-08'), nothing, 'nor a level alone');
  const note = parts(dayCarries(props, '2030-03-06'));
  assert.equal(note[0], 'vb-daynote vb-banner vb-level-critical');
  assert.deepEqual(parts(note[1]), ['Day off']);
  assert.deepEqual((parts(note[2])[0] as TemplateResult[]).map(parts), [['Gate B'], ['From 07:00']], 'its lines');
  assert.equal(
    parts(dayCarries(props, '2030-03-02'))[0],
    'vb-daynote',
    'a note without a level has no colour of its own',
  );

  const strips = parts(bandStrips(props, week('2030-03-04')));
  assert.equal(strips[0], '--days:7');
  const [band] = strips[1] as TemplateResult[];
  assert.deepEqual(parts(band), [
    'vb-banner vb-band vb-level-warning', // a level's letters alone, so a level is one class
    'Road closed',
    'grid-column:3 / 6', // over Tuesday to Thursday, after the column of hours
    'Road closed',
  ]);
  assert.equal(bandStrips(props, week('2030-03-11')), nothing, 'a week the band does not cover');
  const timed = { ...props, bands: [{ ...props.bands[0], from: '2030-03-05T07:00:00Z', to: '2030-03-07T18:00:00Z' }] };
  const [inAgenda] = dayBands(timed, '2030-03-06') as TemplateResult[];
  assert.match(String(parts(inAgenda)[1]), /^Road closed · .+ – .+$/, 'its label, and from when to when');
  assert.equal(dayBands(props, '2030-03-04'), nothing);
});

test("a shell's parts a host leaves out are not drawn, one as tall as its content is stacked, and it says whole px", () => {
  assert.equal(chromeCss('#s'), '');
  assert.equal(
    chromeCss('#s', { bar: false, tabs: false, marks: true }),
    '#s .ui-bar,#s .ui-stack-tabs{display:none}#s{--ui-bar-height:0px}',
  );
  assert.match(chromeCss('#s', {}, 'content'), /^#s\{height:auto;overflow:visible\}#s \.ui-desk\{position:relative/);
  assert.equal(breakpointsOf(undefined), undefined);
  assert.deepEqual(breakpointsOf({ phone: 479.6, compact: -1, single: Number.NaN }), { phone: 480 });
  assert.equal(breakpointsOf({ compact: 1e6 }), undefined, 'none past any window');
  assert.deepEqual(breakpointsOf({ compact: 700 }, 'content'), { compact: 700, phone: 99_999 }, 'always stacked');
});

test("a surface's buttons and blocks become the window's events, of the view drawn there now", () => {
  assert.deepEqual(actionEvent('crm', { name: 'open', context: { id: 7 } }), {
    type: 'action',
    view: 'crm',
    name: 'open',
    context: { id: 7 },
  });
  assert.deepEqual(actionEvent('crm', null), { type: 'action', view: 'crm' });
  assert.deepEqual(actionEvent('crm', { name: 3 }), { type: 'action', view: 'crm' });
  const refund = { type: 'operation', name: 'refund', input: { id: 'r1' } };
  assert.deepEqual(blockEvent(undefined, refund), refund, 'an operation, wherever it is drawn');
  assert.deepEqual(blockEvent('crm', { type: 'view', action: 'sort', field: 'amount' }), {
    type: 'view',
    action: 'sort',
    field: 'amount',
    view: 'crm',
  });
  assert.equal(blockEvent(undefined, { type: 'view', action: 'sort' }), undefined, "a view's action only in a view");
  for (const detail of [null, 'sort', { type: 'close' }, { type: 'operation', name: '' }])
    assert.equal(blockEvent('crm', detail), undefined, JSON.stringify(detail));

  const host = new EventTarget() as unknown as Element; // the element a surface is drawn in, for its events alone
  const act = (detail: unknown) => host.dispatchEvent(new CustomEvent(BLOCK_ACTION, { detail }));
  const crm: WindowEvent[] = [],
    notes: WindowEvent[] = [];
  routeBlockActions(host, 'crm', (e) => crm.push(e));
  act({ type: 'view', action: 'sort', field: 'amount' });
  act({ type: 'close' });
  routeBlockActions(host, 'notes', (e) => notes.push(e)); // the same element, now drawing another view
  act({ type: 'view', action: 'slide', to: 2 });
  stopBlockActions(host);
  act({ type: 'operation', name: 'refund' });
  stopBlockActions(host);
  assert.deepEqual(crm, [{ type: 'view', action: 'sort', field: 'amount', view: 'crm' }]);
  assert.deepEqual(notes, [{ type: 'view', action: 'slide', to: 2, view: 'notes' }], 'once each, and nothing after');
});

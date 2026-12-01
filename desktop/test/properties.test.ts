// The shell's readers of what comes from outside it, for any input (fast-check): the start-up line (start.ts), taken
// only as the schema has it; the addresses pages go to (routes.ts), where only the launcher's own origin keeps the main
// window and only an app's page the launcher opens shows in it; and the room the launcher says its bar and sidebar
// take, which leaves a page the rest of the window (layout.ts).
import assert from 'node:assert/strict';
import test from 'node:test';
import fc from 'fast-check';
import { frame, readInset } from '../src/layout.js';
import {
  launcherOrigin,
  mayNavigate,
  mayOpen,
  opening,
  pageGoing,
  pageOrigin,
  place,
  type Place,
} from '../src/routes.js';
import { FIELDS, readStart } from '../src/start.js';

/** A port the launcher may have: plain http's own (80) leaves no port in its URL. */
const port = fc.integer({ min: 1, max: 65_535 }).filter((n) => n !== 80);
const launcher = port.map((n) => `http://127.0.0.1:${n}`);
const version = fc
  .tuple(fc.nat(999_999), fc.nat(999_999), fc.nat(999_999), fc.option(fc.stringMatching(/^[0-9A-Za-z.-]{1,40}$/)))
  .map(([major, minor, patch, pre]) => `${major}.${minor}.${patch}${pre === null ? '' : '-' + pre}`);
const started = fc.record({
  skalet: version,
  launcher,
  pid: fc.integer({ min: 1, max: 2 ** 31 }),
  data: fc.string({ minLength: 1 }),
});
const existing = fc.record({
  existing: fc.constant(true as const),
  skalet: version,
  launcher,
  pid: fc.integer({ min: 1, max: 2 ** 31 }),
});
const line = fc.oneof(started, existing);
const fieldsOf = (value: object): readonly string[] => ('existing' in value ? FIELDS.existing : FIELDS.started);

test('every start-up line the schema allows is read as it is', () => {
  fc.assert(fc.property(started, (value) => assert.deepEqual(readStart(value), { existing: false, ...value })));
  fc.assert(fc.property(existing, (value) => assert.deepEqual(readStart(value), { ...value })));
});

test('a start-up line without one of its fields, or with one more, is refused', () => {
  fc.assert(
    fc.property(line, fc.nat(), (value, which) => {
      const fields = fieldsOf(value);
      const left = fields[which % fields.length] ?? '';
      const without: Record<string, unknown> = { ...value };
      delete without[left];
      // Without "existing", a line is read as a Skalet that started, which has fields of its own.
      assert.throws(() => readStart(without), left === 'existing' ? /no "data"/ : new RegExp(`no "${left}"`));
    }),
  );
  const known: readonly string[] = [...FIELDS.started, ...FIELDS.existing];
  const extra = fc.string({ minLength: 1 }).filter((name) => !known.includes(name));
  // One that already owns the folder carries no other field; a started one may carry its parts', which it doesn't read.
  fc.assert(
    fc.property(existing, extra, fc.jsonValue(), (value, name, more) => {
      assert.throws(() => readStart({ ...value, [name]: more }), /which the schema does not/);
    }),
  );
  fc.assert(
    fc.property(started, extra, fc.jsonValue(), (value, name, more) => {
      assert.deepEqual(readStart({ ...value, [name]: more }), { existing: false, ...value });
    }),
  );
});

test('whatever object a line is, the shell reads a launcher on 127.0.0.1 from it, or refuses it with an Error', () => {
  fc.assert(
    fc.property(
      fc.oneof(line, fc.object(), fc.dictionary(fc.constantFrom(...FIELDS.started), fc.jsonValue())),
      (value) => {
        try {
          const read = readStart(value);
          assert.equal(launcherOrigin(read.launcher), read.launcher);
        } catch (error) {
          assert.ok(error instanceof Error);
        }
      },
    ),
  );
});

test("the launcher's origin is plain http on 127.0.0.1 with a port, or none", () => {
  fc.assert(fc.property(port, (n) => launcherOrigin(`http://127.0.0.1:${n}/`) === `http://127.0.0.1:${n}`));
  fc.assert(
    fc.property(fc.oneof(fc.string(), fc.webUrl({ withQueryParameters: true, withFragments: true })), (address) => {
      const origin = launcherOrigin(address);
      assert.ok(origin === undefined || /^http:\/\/127\.0\.0\.1:\d+$/.test(origin), origin);
    }),
  );
});

test("only the launcher's own origin keeps the main window, and a child window opens where it may go", () => {
  const address = fc.oneof(fc.string(), fc.webUrl({ withQueryParameters: true, withFragments: true }), launcher);
  fc.assert(
    fc.property(address, launcher, (where, origin) => {
      const kind: Place = place(where, origin);
      if (mayNavigate(kind, true)) assert.equal(URL.parse(where)?.origin, origin, where);
      assert.equal(mayOpen(kind), mayNavigate(kind, false), where);
      if (kind === 'local') assert.equal(URL.parse(where)?.protocol, 'http:');
    }),
  );
});

test("an app's page shows in the main window only as the launcher opens it, and stays on its own origin there", () => {
  const address = fc.oneof(fc.string(), fc.webUrl({ withQueryParameters: true, withFragments: true }), launcher);
  const disposition = fc.constantFrom('default', 'foreground-tab', 'background-tab', 'new-window', 'other');
  fc.assert(
    fc.property(address, launcher, fc.boolean(), disposition, (where, origin, fromLauncher, how) => {
      const kind = place(where, origin);
      const opened = opening(kind, fromLauncher, how);
      if (opened === 'page') assert.ok(kind === 'local' && fromLauncher && how !== 'new-window', where);
      if (opened === 'window') assert.ok(mayOpen(kind), where);
      assert.equal(opened === 'browser', kind === 'web', where);
    }),
  );
  fc.assert(
    fc.property(address, fc.webUrl(), launcher, (where, page, origin) => {
      const own = new URL(page).origin;
      const going = pageGoing(where, own, origin);
      if (going === 'stay')
        assert.ok(where === '' || where === 'about:blank' || URL.parse(where)?.origin === own, where);
      if (going === 'page') assert.equal(place(where, origin), 'local', where);
      const named = pageOrigin(where, origin);
      if (named !== null) assert.ok(URL.parse(named)?.origin === named && place(named, origin) === 'local', where);
    }),
  );
});

test('whatever room the launcher says it takes, a page has the rest of the window, in whole pixels', () => {
  const size = fc.nat(20_000);
  const number = fc.oneof(fc.double(), fc.integer({ min: -1000, max: 5000 }));
  fc.assert(
    fc.property(size, size, number, number, number, fc.double(), (width, height, top, right, bottom, zoom) => {
      const room = readInset(top, right, bottom) ?? { top: 0, right: 0, bottom: 0 };
      const page = frame({ width, height }, room, zoom);
      for (const value of Object.values(page)) assert.ok(Number.isInteger(value) && value >= 0, JSON.stringify(page));
      assert.equal(page.x, 0);
      assert.ok(page.y + page.height <= height);
      if (room.bottom === 0) assert.equal(page.y + page.height, height);
      assert.ok(page.width <= width);
      if (readInset(top, right, bottom) === undefined) assert.deepEqual(page, { x: 0, y: 0, width, height });
    }),
  );
});

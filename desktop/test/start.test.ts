// The start-up line as the shell reads it (start.ts), held to schemas/start.schema.json, the contract Skalet's core
// prints it by: the same two forms with the same fields, all required and no other, and the same patterns.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { FIELDS, PATTERNS, readStart } from '../src/start.js';

const SCHEMA = path.join(import.meta.dirname, '..', '..', '..', 'schemas', 'start.schema.json');

type Form = {
  required: string[];
  additionalProperties: unknown;
  properties: Record<
    string,
    { $ref?: string; const?: unknown; minimum?: number; minLength?: number; anyOf?: unknown[] }
  >;
};
type Schema = { oneOf: Form[]; $defs: Record<string, { pattern: string }> };

const started = { skalet: '0.1.0', launcher: 'http://127.0.0.1:4100', door: null, pid: 123, data: '/path' };
const existing = { existing: true, skalet: '0.1.0', launcher: 'http://127.0.0.1:4100', pid: 123 };

test("the shell reads the start-up line by the schema's fields and patterns", () => {
  const schema = JSON.parse(readFileSync(SCHEMA, 'utf8')) as Schema;
  const [startedForm, existingForm] = schema.oneOf;
  assert.ok(startedForm && existingForm && schema.oneOf.length === 2, 'two forms');
  for (const [form, fields] of [
    [startedForm, FIELDS.started],
    [existingForm, FIELDS.existing],
  ] as const) {
    assert.deepEqual([...form.required].sort(), [...fields].sort(), 'every field required');
    assert.deepEqual(Object.keys(form.properties).sort(), [...fields].sort(), 'and no other');
    assert.equal(form.additionalProperties, false);
    assert.equal(form.properties.skalet?.$ref, '#/$defs/version');
    assert.equal(form.properties.launcher?.$ref, '#/$defs/launcher');
    assert.equal(form.properties.pid?.minimum, 1);
  }
  assert.equal(schema.$defs.version?.pattern, PATTERNS.version);
  assert.equal(schema.$defs.launcher?.pattern, PATTERNS.launcher);
  assert.deepEqual(startedForm.properties.door?.anyOf, [{ type: 'null' }, { type: 'string', pattern: PATTERNS.door }]);
  assert.equal(startedForm.properties.data?.minLength, 1);
  assert.equal(existingForm.properties.existing?.const, true);
});

test('a Skalet that started, and one that already owns the data folder', () => {
  assert.deepEqual(readStart(started), { existing: false, ...started });
  const door = { ...started, door: 'http://192.168.1.20:4101', skalet: '1.2.3-rc.1' };
  assert.deepEqual(readStart(door), { existing: false, ...door });
  assert.deepEqual(readStart(existing), existing);
});

test('a line the schema refuses is refused, saying why', () => {
  const refused: [object, RegExp][] = [
    [{}, /no "skalet"/],
    [{ ...started, pid: undefined }, /no "pid"/],
    [{ ...started, extra: 1 }, /has "extra"/],
    [{ ...started, existing: false }, /"existing" is not true/],
    [{ ...started, door: 4101 }, /"door" is neither null nor an http address/],
    [{ ...existing, data: '/path' }, /has "data"/],
    [{ skalet: '0.1.0', launcher: 'http://127.0.0.1:4100' }, /no "door"/],
    [{ ...started, skalet: 'v0.1.0' }, /"skalet" is not a version/],
    [{ ...started, skalet: 1 }, /"skalet" is not a version/],
    [{ ...started, launcher: 'http://192.168.1.20:4100' }, /"launcher" is not plain http on 127\.0\.0\.1/],
    [{ ...started, launcher: 'http://localhost:4100' }, /"launcher"/],
    [{ ...started, launcher: 'http://127.0.0.1:4100/' }, /"launcher"/],
    [{ ...started, launcher: 'https://127.0.0.1:4100' }, /"launcher"/],
    [{ ...started, launcher: 'http://127.0.0.1:99999' }, /"launcher"/],
    [{ ...started, launcher: 'http://127.0.0.1:0' }, /"launcher"/],
    [{ ...existing, launcher: 'http://example.com:4100' }, /"launcher"/],
    [{ ...started, pid: 0 }, /"pid"/],
    [{ ...started, pid: 1.5 }, /"pid"/],
    [{ ...started, pid: '123' }, /"pid"/],
    [{ ...started, door: 'http://192.168.1.20:4101/door' }, /"door"/],
    [{ ...started, door: 'https://192.168.1.20' }, /"door"/],
    [{ ...started, data: '' }, /"data"/],
    [{ ...existing, existing: 'yes' }, /"existing" is not true/],
  ];
  for (const [line, reason] of refused) {
    // undefined stands for a field left out, as JSON has no undefined
    const value = JSON.parse(JSON.stringify(line)) as object;
    assert.throws(() => readStart(value), reason, JSON.stringify(value));
  }
});

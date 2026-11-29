// The SDK's validator against the cases Skalet's own is held to (internal/jsonschema/parity_test.go): the same values
// held and refused, the same schemas refused; and, for any JSON value, a check that answers rather than throws.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import fc from 'fast-check';
import { compileSchema } from '../src/schema.ts';

type Cases = { cases: { schema: unknown; valid: unknown[]; invalid: unknown[] }[]; refused: unknown[] };
const file = JSON.parse(
  readFileSync(new URL('../../schemas/testdata/validation.json', import.meta.url), 'utf8'),
) as Cases;

test("each case holds its valid values and refuses its invalid ones, as Skalet's validator does", () => {
  for (const c of file.cases) {
    const check = compileSchema(c.schema);
    for (const value of c.valid)
      assert.equal(check(value), undefined, `${JSON.stringify(c.schema)} refuses ${JSON.stringify(value)}`);
    for (const value of c.invalid)
      assert.notEqual(check(value), undefined, `${JSON.stringify(c.schema)} holds ${JSON.stringify(value)}`);
  }
});

test("a schema Skalet's validator doesn't take is refused as it is compiled", () => {
  for (const raw of file.refused) assert.throws(() => compileSchema(raw), Error, JSON.stringify(raw));
});

test('a refusal says where and why', () => {
  const check = compileSchema({
    type: 'object',
    properties: { items: { type: 'array', items: { type: 'string' } } },
    required: ['items'],
  });
  assert.equal(check({}), '/items: required');
  assert.equal(check({ items: ['a', 2] }), '/items/1: expected string, received integer');
  assert.equal(compileSchema({ $ref: '#/$defs/missing' })(1), '/: unknown reference missing');
});

test('for any JSON value, every case answers and never throws', () => {
  const checks = file.cases.map((c) => compileSchema(c.schema));
  fc.assert(
    fc.property(fc.jsonValue(), (value) => {
      for (const check of checks) {
        const said = check(value);
        assert.ok(said === undefined || typeof said === 'string');
      }
    }),
  );
});

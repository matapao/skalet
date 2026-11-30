// The SDK's validator against the cases Skalet's own is held to (internal/jsonschema/parity_test.go): the same values
// held and refused, the same schemas refused; and, for any JSON value, a check that answers rather than throws.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import fc from 'fast-check';
import { compileSchema } from '../src/schema.ts';

/** A case atLimits takes a check to its limits for most values: its own values are checked, not every JSON value. */
type Cases = {
  cases: { schema: unknown; valid: unknown[]; invalid: unknown[]; atLimits?: boolean }[];
  refused: unknown[];
};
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

test('a schema that applies itself to the same value again is refused, and a check stops at its limits and fails whole', () => {
  assert.throws(
    () => compileSchema({ $defs: { a: { $ref: '#/$defs/a' } }, $ref: '#/$defs/a' }),
    /\$ref: #\/\$defs\/a applies itself to the same value again/,
  );
  assert.throws(
    () => compileSchema({ $defs: { a: { anyOf: [{ $ref: '#/$defs/b' }] }, b: { oneOf: [{ $ref: '#/$defs/a' }] } } }),
    /applies itself to the same value again/,
  );
  const tree = compileSchema({ $defs: { t: { type: 'array', items: { $ref: '#/$defs/t' } } }, $ref: '#/$defs/t' });
  const deep = (n: number): unknown[] => (n ? [deep(n - 1)] : []);
  assert.equal(tree(deep(511)), undefined, 'within the depth');
  assert.equal(
    tree(deep(513)),
    '/: too complex to check: more than 4194304 schemas applied, or 1024 within each other',
  );
  // the limit reached in the oneOf's second option, after its first matched: the check fails whole
  const defs: Record<string, unknown> = { a30: {} };
  for (let i = 0; i < 30; i++)
    defs[`a${i}`] = { anyOf: [{ $ref: `#/$defs/a${i + 1}`, const: 0 }, { $ref: `#/$defs/a${i + 1}` }] };
  const blowup = compileSchema({ $defs: defs, oneOf: [{ type: 'string' }, { $ref: '#/$defs/a0' }] });
  assert.match(blowup('x') ?? '', /^\/: too complex to check/);
  assert.equal(blowup(0), undefined);
});

test('for any JSON value, every case answers and never throws', () => {
  const checks = file.cases.filter((c) => !c.atLimits).map((c) => compileSchema(c.schema));
  fc.assert(
    fc.property(fc.jsonValue(), (value) => {
      for (const check of checks) {
        const said = check(value);
        assert.ok(said === undefined || typeof said === 'string');
      }
    }),
  );
});

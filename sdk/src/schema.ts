// A JSON Schema as Skalet's own validator reads it (internal/jsonschema): the same keywords, the same annotations
// ignored and any other keyword refused, so an app checks a tool's input exactly as Skalet did before it called the
// app. schemas/testdata/validation.json holds the two to the same answers.

/** A check of one value: undefined when it holds, else where and why not ("/a/0: expected string, received number"). */
export type Check = (value: unknown) => string | undefined;

/** Keywords that only describe: they never change validity. */
const IGNORED = new Set(['$schema', '$id', '$comment', 'default', 'format', 'description', 'title', 'examples']);

type Compiled = {
  any?: boolean;
  none?: boolean;
  types?: string[];
  properties?: Map<string, Compiled>;
  required?: string[];
  additional?: Compiled;
  propertyNames?: Compiled;
  items?: Compiled;
  minItems?: number;
  maxItems?: number;
  minLength?: number;
  maxLength?: number;
  minProperties?: number;
  maxProperties?: number;
  trim?: boolean;
  pattern?: RegExp;
  enum?: unknown[];
  const?: { value: unknown };
  minimum?: number;
  maximum?: number;
  exclusiveMinimum?: number;
  exclusiveMaximum?: number;
  oneOf?: Compiled[];
  anyOf?: Compiled[];
  ref?: string;
  defs?: Map<string, Compiled>;
};

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);

function count(raw: unknown, key: string): number {
  if (typeof raw !== 'number' || !Number.isInteger(raw) || raw < 0) throw new Error(`${key}: expected a count`);
  return raw;
}
function bound(raw: unknown, key: string): number {
  if (typeof raw !== 'number' || !Number.isFinite(raw)) throw new Error(`${key}: expected a number`);
  return raw;
}
function names(raw: unknown, key: string): string[] {
  if (!Array.isArray(raw) || !raw.every((n) => typeof n === 'string')) throw new Error(`${key}: expected names`);
  return raw;
}

/** One schema compiled, every keyword checked; an error names the first it can't take. */
function compile(raw: unknown): Compiled {
  if (typeof raw === 'boolean') return raw ? { any: true } : { none: true };
  if (!isObject(raw)) throw new Error('a schema must be an object or a boolean');
  const keys = Object.keys(raw).sort();
  if (!keys.length) return { any: true };
  const s: Compiled = {};
  const subs = (v: unknown, key: string) => {
    if (!isObject(v)) throw new Error(`${key}: expected an object of schemas`);
    return new Map(Object.entries(v).map(([name, sub]) => [name, compile(sub)]));
  };
  for (const key of keys) {
    const v = raw[key];
    if (key === 'type') s.types = typeof v === 'string' ? [v] : names(v, key);
    else if (key === 'properties') s.properties = subs(v, key);
    else if (key === 'required') s.required = names(v, key);
    else if (key === 'additionalProperties') s.additional = compile(v);
    else if (key === 'propertyNames') s.propertyNames = compile(v);
    else if (key === 'items') s.items = compile(v);
    else if (key === 'minItems' || key === 'maxItems' || key === 'minLength' || key === 'maxLength')
      s[key] = count(v, key);
    else if (key === 'minProperties' || key === 'maxProperties') s[key] = count(v, key);
    else if (key === 'pattern') {
      if (typeof v !== 'string') throw new Error('pattern: expected a pattern');
      // nosemgrep: javascript.lang.security.audit.detect-non-literal-regexp.detect-non-literal-regexp -- a pattern of the app's own tool schemas, in its own package; Skalet checked the same input with RE2 first
      s.pattern = new RegExp(v, 'u');
    } else if (key === 'x-skalet-prepare') {
      if (v !== 'trim') throw new Error('x-skalet-prepare: expected trim');
      s.trim = true;
    } else if (key === 'enum') {
      if (!Array.isArray(v)) throw new Error('enum: expected a list');
      s.enum = v;
    } else if (key === 'const') s.const = { value: v };
    else if (key === 'minimum' || key === 'maximum' || key === 'exclusiveMinimum' || key === 'exclusiveMaximum')
      s[key] = bound(v, key);
    else if (key === 'oneOf' || key === 'anyOf') {
      if (!Array.isArray(v)) throw new Error(`${key}: expected a list of schemas`);
      s[key] = v.map(compile);
    } else if (key === '$ref') {
      if (typeof v !== 'string' || !v.startsWith('#/$defs/') || v === '#/$defs/')
        throw new Error('$ref: only local #/$defs references are supported');
      s.ref = v.slice('#/$defs/'.length);
    } else if (key === '$defs') s.defs = subs(v, key);
    else if (!IGNORED.has(key)) throw new Error(`${key}: unsupported keyword`);
  }
  return s;
}

function kindOf(value: unknown): string {
  if (value === null) return 'null';
  if (typeof value === 'boolean') return 'boolean';
  if (typeof value === 'string') return 'string';
  if (typeof value === 'number') return Number.isInteger(value) ? 'integer' : 'number';
  if (Array.isArray(value)) return 'array';
  return isObject(value) ? 'object' : 'unknown';
}

/** Two JSON values the same: numbers by value, objects whatever their key order. */
function equal(a: unknown, b: unknown): boolean {
  if (Array.isArray(a)) return Array.isArray(b) && a.length === b.length && a.every((v, i) => equal(v, b[i]));
  if (isObject(a)) {
    if (!isObject(b)) return false;
    const keys = Object.keys(a);
    return keys.length === Object.keys(b).length && keys.every((k) => Object.hasOwn(b, k) && equal(a[k], b[k]));
  }
  return a === b;
}

/** A string's length in code points, as Go counts runes: a surrogate pair is one, a lone surrogate one too. */
function codePoints(v: string): number {
  let n = 0;
  for (let i = 0; i < v.length; i++, n++) {
    const high = v.charCodeAt(i);
    const low = v.charCodeAt(i + 1);
    if (high >= 0xd800 && high <= 0xdbff && low >= 0xdc00 && low <= 0xdfff) i++;
  }
  return n;
}

/** The schemas s applies to the very value it checks: each option of anyOf and oneOf, and its reference's (named). */
function inPlace(s: Compiled, root: Compiled): { to: Compiled; ref?: string }[] {
  const next: { to: Compiled; ref?: string }[] = [...(s.anyOf ?? []), ...(s.oneOf ?? [])].map((to) => ({ to }));
  const target = s.ref === undefined ? undefined : root.defs?.get(s.ref);
  if (s.ref !== undefined && target) next.push({ to: target, ref: s.ref });
  return next;
}

/** Every schema s holds, whatever it applies them to. */
function parts(s: Compiled): Compiled[] {
  const named = [...(s.properties?.values() ?? []), ...(s.defs?.values() ?? [])];
  const one = [s.additional, s.propertyNames, s.items].filter((sub) => sub !== undefined);
  return [...(s.anyOf ?? []), ...(s.oneOf ?? []), ...named, ...one];
}

/** Throws when some schema in root applies itself to the same value again through $ref, anyOf and oneOf alone, as
 *  Skalet's validator refuses it: a check of a value against it would never end. One that reaches itself only through
 *  a property's, an item's or a key's schema checks a part of the value each time, which ends with the value. */
function progresses(root: Compiled) {
  const state = new Map<Compiled, 'open' | 'closed'>();
  const visit = (to: Compiled, ref?: string) => {
    const seen = state.get(to);
    if (seen === 'closed') return;
    if (seen === 'open')
      throw new Error(
        ref === undefined
          ? 'anyOf, oneOf: an option applies its own schema to the same value again, so no check of it would end'
          : `$ref: #/$defs/${ref} applies itself to the same value again, through $ref, anyOf and oneOf alone, so no check of it would end`,
      );
    state.set(to, 'open');
    for (const next of inPlace(to, root)) visit(next.to, next.ref);
    state.set(to, 'closed');
  };
  const every = (s: Compiled) => {
    visit(s);
    for (const part of parts(s)) every(part);
  };
  every(root);
}

/** The limits of checking one value, the same as Skalet's validator's (internal/jsonschema), counted the same way: the
 *  schemas applied to a value and its parts, each a step; and how deep they apply within each other at once. */
const VALIDATION_STEPS = 1 << 22;
const VALIDATION_DEPTH = 1024;
/** One value's check as it goes: the steps taken, how deep it is now, and whether it went past either limit. */
type Walk = { steps: number; depth: number; over: boolean };

/** Where a failure is, as a JSON Pointer of its path. */
const at = (path: string[]) => '/' + path.join('/');
type Failure = { path: string[]; message: string };
const fails = (path: string[], message: string): Failure => ({ path: [...path], message });

function check(s: Compiled, root: Compiled, value: unknown, path: string[], w: Walk): Failure | undefined {
  w.steps++;
  if (w.over || w.steps > VALIDATION_STEPS || w.depth >= VALIDATION_DEPTH) {
    w.over = true;
    return fails(path, 'too complex to check');
  }
  w.depth++;
  try {
    return checkHere(s, root, value, path, w);
  } finally {
    w.depth--;
  }
}

function checkHere(s: Compiled, root: Compiled, value: unknown, path: string[], w: Walk): Failure | undefined {
  if (s.none) return fails(path, 'not allowed');
  if (s.any) return undefined;
  if (s.ref !== undefined) {
    const target = root.defs?.get(s.ref);
    if (!target) return fails(path, `unknown reference ${s.ref}`);
    const failed = check(target, root, value, path, w);
    if (failed) return failed;
  }
  const kind = kindOf(value);
  if (s.types && !s.types.some((t) => t === kind || (t === 'number' && kind === 'integer')))
    return fails(path, `expected ${s.types.join(' or ')}, received ${kind}`);
  if (s.const && !equal(s.const.value, value)) return fails(path, 'invalid value');
  if (s.enum && !s.enum.some((option) => equal(option, value))) return fails(path, 'invalid option');
  if (typeof value === 'string') {
    const v = s.trim ? value.trim() : value; // JavaScript's trim, which Go's Trim follows
    const length = codePoints(v);
    if (s.minLength !== undefined && length < s.minLength)
      return fails(path, `too small: expected at least ${s.minLength} characters`);
    if (s.maxLength !== undefined && length > s.maxLength)
      return fails(path, `too big: expected at most ${s.maxLength} characters`);
    if (s.pattern && !s.pattern.test(v)) return fails(path, `invalid string: must match pattern ${s.pattern.source}`);
    return combinations(s, root, v, path, w); // the string as trimmed, as Skalet's validator gives anyOf and oneOf
  } else if (typeof value === 'number') {
    if (
      (s.minimum !== undefined && value < s.minimum) ||
      (s.exclusiveMinimum !== undefined && value <= s.exclusiveMinimum)
    )
      return fails(path, 'too small');
    if (
      (s.maximum !== undefined && value > s.maximum) ||
      (s.exclusiveMaximum !== undefined && value >= s.exclusiveMaximum)
    )
      return fails(path, 'too big');
  } else if (Array.isArray(value)) {
    if (s.minItems !== undefined && value.length < s.minItems)
      return fails(path, `too small: expected at least ${s.minItems} items`);
    if (s.maxItems !== undefined && value.length > s.maxItems)
      return fails(path, `too big: expected at most ${s.maxItems} items`);
    if (s.items) {
      for (const [i, item] of value.entries()) {
        const failed = check(s.items, root, item, [...path, String(i)], w);
        if (failed) return failed;
      }
    }
  } else if (isObject(value)) {
    const failed = checkObject(s, root, value, path, w);
    if (failed) return failed;
  }
  return combinations(s, root, value, path, w);
}

function checkObject(
  s: Compiled,
  root: Compiled,
  v: Record<string, unknown>,
  path: string[],
  w: Walk,
): Failure | undefined {
  const keys = Object.keys(v).sort();
  if (s.minProperties !== undefined && keys.length < s.minProperties)
    return fails(path, `too small: expected at least ${s.minProperties} properties`);
  if (s.maxProperties !== undefined && keys.length > s.maxProperties)
    return fails(path, `too big: expected at most ${s.maxProperties} properties`);
  for (const name of s.required ?? []) if (!Object.hasOwn(v, name)) return fails([...path, name], 'required');
  for (const key of keys) {
    if (s.propertyNames) {
      const failed = check(s.propertyNames, root, key, [...path, key], w);
      if (failed) return failed;
    }
    const child = s.properties?.get(key);
    if (child) {
      const failed = check(child, root, v[key], [...path, key], w);
      if (failed) return failed;
    } else if (s.additional) {
      if (s.additional.none) return fails(path, `unrecognized key: ${JSON.stringify(key)}`);
      const failed = check(s.additional, root, v[key], [...path, key], w);
      if (failed) return failed;
    }
  }
  return undefined;
}

function combinations(s: Compiled, root: Compiled, value: unknown, path: string[], w: Walk): Failure | undefined {
  if (s.anyOf?.length) {
    let first: Failure | undefined;
    for (const option of s.anyOf) {
      const failed = check(option, root, value, path, w);
      if (!failed) {
        first = undefined;
        break;
      }
      first ??= failed;
    }
    if (first) return first;
  }
  if (s.oneOf?.length) {
    let matches = 0;
    let closest: Failure | undefined;
    for (const option of s.oneOf) {
      const failed = check(option, root, value, path, w);
      if (!failed) matches++;
      else if (!closest || failed.path.length > closest.path.length) closest = failed;
    }
    if (matches === 0) return closest;
    if (matches > 1) return fails(path, 'matches more than one option');
  }
  return undefined;
}

/** A schema compiled into its check; throws when it holds a keyword Skalet's validator doesn't take, or a schema that
 *  applies itself to the same value again. A check past its limits fails whole, whatever it found before. */
export function compileSchema(raw: unknown): Check {
  const root = compile(raw);
  progresses(root);
  return (value) => {
    const w: Walk = { steps: 0, depth: 0, over: false };
    const failed = check(root, root, value, [], w);
    if (w.over)
      return `/: too complex to check: more than ${VALIDATION_STEPS} schemas applied, or ${VALIDATION_DEPTH} within each other`;
    return failed && `${at(failed.path)}: ${failed.message}`;
  };
}

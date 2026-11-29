// Frames for what changes things, beyond the yes itself:
//   - a preview of exactly what leaves, drawn from the call's own input beside the ask (a message as a message, a
//     payment as a payment, many rows as a table), for the host's operations and for what the processor asks alike;
//   - a change set: the rows a call would change, each with its own tick, so the person accepts all of them or some;
//   - sign-off by several people: an ask that needs n different people's yes before it goes.
// Who answered is said by the host with each event ({ by: { name, window } }); the window does not check identities,
// and accounts say so ("named in the window, not verified").
import { z } from 'zod';
import { changedFields } from './changes.js';
import type { Form, Operation } from './operations.js';
import type { Row } from './results.js';
import { asText } from './format.js';

/** A preview: a panel (card and how to read the payload) shown beside an ask, from the payload kept by reference. */
export type PreviewPanel = {
  card: string;
  pick?: string;
  layout?: string;
  title?: string;
  map?: Record<string, string>;
  columns?: string[];
};
/** The host's own rule for a tool the processor may call: which tool, and how to show its input. */
export type PreviewRule = {
  tool: string | RegExp;
  panel: (input: Record<string, unknown>) => PreviewPanel | undefined;
};

/** How to preview a payload, when nothing more fitting is set: as the first card offered that shows it (a block's own
 *  preview: a message, a payment, a set of changes), or many rows as a table. Otherwise nothing. */
export function previewOf(
  input: unknown,
  cards: Iterable<{
    name: string;
    preview?: (input: Record<string, unknown>) => { layout?: string; title: string; pick?: string } | undefined;
  }> = [],
): PreviewPanel | undefined {
  if (!input || typeof input !== 'object' || Array.isArray(input))
    return objects(input) ? { card: 'table', title: `${input.length} rows, exactly as they will go` } : undefined;
  const o = input as Record<string, unknown>;
  const offered = [...cards];
  for (const card of offered) {
    const shown = card.preview?.(o);
    if (shown) return { card: card.name, ...shown };
  }
  // an HTTP API's request (a connector's tool): what goes is its body, beside the path and query
  if (o.body && typeof o.body === 'object' && !Array.isArray(o.body)) {
    const inner = previewOf(o.body, offered);
    if (inner && !inner.pick) return { ...inner, pick: 'body' };
  }
  for (const [k, v] of Object.entries(o))
    if (objects(v)) return { card: 'table', pick: k, title: `${v.length} ${k}, exactly as they will go` };
  return undefined;
}
/** A payload's field named as one of these, if it has one. */
export const has = (o: Record<string, unknown>, re: RegExp) => Object.keys(o).find((k) => re.test(k));
/** Rows: objects, one or more. */
export const objects = (v: unknown): v is Row[] =>
  Array.isArray(v) && v.length > 0 && v.every((x) => x && typeof x === 'object' && !Array.isArray(x));

/** The rows of a change set, each with its own tick (on by default): fields row_0, row_1, … */
export function changeSetForm(
  rows: Row[],
  o: { title?: string; message?: string; key?: (r: Row, i: number) => string; describe?: (r: Row) => string } = {},
): Form {
  const key = o.key ?? ((r: Row, i: number) => asText(r.id ?? r.key ?? r.order ?? r.number ?? i + 1));
  const describe = o.describe ?? ((r: Row) => describeChange(r));
  return {
    title: o.title ?? `Make these ${rows.length} changes?`,
    message: o.message ?? 'Untick any you do not want. Only the ticked ones are made.',
    fields: Object.fromEntries(
      rows.map((r, i) => [`row_${i}`, { type: 'boolean', title: `${key(r, i)}: ${describe(r)}`, default: true }]),
    ),
  };
}
/** "status late → refunded; refund 0 → 149", or the row's fields when it has no before and after. */
export function describeChange(r: Row): string {
  const b = r.before as Row | undefined,
    a = r.after as Row | undefined;
  if (b && a && typeof b === 'object' && typeof a === 'object') {
    return (
      changedFields(b, a)
        .map(([k, was, now]) => `${k} ${fmt(was)} → ${fmt(now)}`)
        .join('; ') || 'no change'
    );
  }
  return Object.entries(r)
    .filter(([, v]) => v === null || typeof v !== 'object')
    .slice(0, 5)
    .map(([k, v]) => `${k} ${fmt(v)}`)
    .join(', ');
}
const fmt = (v: unknown) => {
  if (v === null || v === undefined || v === '') return '—';
  return typeof v === 'object' ? JSON.stringify(v) : asText(v);
};
/** The rows the person kept ticked. */
export const acceptedRows = <T>(rows: T[], answer: Record<string, unknown> | null): T[] =>
  answer ? rows.filter((_, i) => answer[`row_${i}`] !== false) : [];

/** An operation over a set of changes: the person ticks which to make, and run gets only those (answer.accepted). */
export function changeSet(o: {
  name: string;
  description: string;
  effect?: Operation['effect'];
  rows: string;
  key?: (r: Row, i: number) => string;
  run: (accepted: Row[], input: Record<string, unknown>) => unknown;
  input?: Record<string, z.ZodType>;
  approve?: number;
}): Operation {
  return {
    name: o.name,
    description: o.description,
    effect: o.effect ?? 'write',
    approve: o.approve,
    input: o.input ?? {
      [o.rows]: z
        .array(z.record(z.string(), z.unknown()))
        .describe('the rows to change, each with its key and, best, before and after'),
    },
    ask: (input) => changeSetForm((input[o.rows] as Row[] | undefined) ?? [], { key: o.key }),
    run: async (input, answer) => {
      // the host's run may be async: its result, once it is there
      const rows = (input[o.rows] as Row[] | undefined) ?? [];
      const kept = acceptedRows(rows, answer);
      return { made: kept.length, of: rows.length, result: await o.run(kept, input) };
    },
    preview: (input) => ({
      card: 'changes',
      pick: o.rows,
      title: `${((input[o.rows] as Row[] | undefined) ?? []).length} changes, exactly as proposed`,
    }),
  };
}

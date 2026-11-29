// What each of the UI's blocks says of what it holds, in one line (its summary), for a window that shows views as cards:
// a calendar's next event and how many there are, a list of tasks' open ones and the next due, a mail's subject,
// an invoice's total due, how many calls of a batch went how, a notice's most severe level, a map's place, a document's
// first heading. In the view's words and its locale; each block says its own (blocks.ts).
import { wordWith } from './block-words.js';
import { asText, cellIn, ellipsis, isDone, moneyIn, whenIn } from './format.js';
import { LEVELS, severity } from './levels.js';
import type { Row } from './results.js';
import { counted, firstLine, roleOf, timeOf, type Line } from './summary-kit.js';

/** Each block's line, by the block's name. */
export const BLOCK_LINES: Record<string, Line> = {
  events: (_p, d, kit) => {
    const rows = d.rows ?? [],
      start = roleOf(d, 'start'),
      title = roleOf(d, 'title'),
      w = kit.words.summary;
    const count = counted(kit, rows.length, w.events, w.event);
    if (!start || d.shaped?.props?.layout === 'free') return count;
    const now = kit.now ?? Date.now();
    const next = [...rows].sort((a, b) => timeOf(a[start]) - timeOf(b[start])).find((r) => timeOf(r[start]) >= now);
    if (!next) return count;
    const what = [title ? asText(next[title] ?? '') : '', whenIn(next[start], kit.locale, kit.timeZone)]
      .filter(Boolean)
      .join(', ');
    return `${wordWith(w.next, { what })} · ${count}`;
  },
  tasks: (_p, d, kit) => {
    const rows = d.rows ?? [],
      state = roleOf(d, 'state'),
      due = roleOf(d, 'due'),
      title = roleOf(d, 'title') ?? '',
      w = kit.words.summary;
    const open = rows.filter((r) => !state || !isDone(r[state], kit.vocabulary));
    if (!open.length) return w.allDone;
    const next = due
      ? [...open].filter((r) => r[due]).sort((a, b) => asText(a[due]).localeCompare(asText(b[due])))[0]
      : undefined;
    const nextDue =
      next && due
        ? wordWith(w.nextDue, {
            date: whenIn(next[due], kit.locale, kit.timeZone, false),
            what: asText(next[title] ?? ''),
          })
        : '';
    return [wordWith(w.open, { count: cellIn(open.length, undefined, kit.locale) }), nextDue]
      .filter(Boolean)
      .join(' · ');
  },
  message: (_p, d, kit) => {
    const w = kit.words.summary;
    const rows = d.rows ?? [],
      subject = roleOf(d, 'subject') ?? roleOf(d, 'body') ?? '';
    const first = ellipsis(asText(rows[0]?.[subject] ?? ''), 80);
    return rows.length === 1
      ? first
      : [counted(kit, rows.length, w.messages, w.message), first].filter(Boolean).join(' · ');
  },
  money: (_p, d, kit) => {
    const props = d.shaped?.props ?? {},
      currency = asText(props.currency ?? '') || undefined;
    if (props.layout === 'payment') {
      const amount = roleOf(d, 'amount');
      return amount ? moneyIn(d.rows?.[0]?.[amount], currency, kit.locale) : undefined;
    }
    const total = (props.totals as { total?: number } | undefined)?.total;
    return total === undefined
      ? undefined
      : wordWith(kit.words.summary.due, { amount: moneyIn(total, currency, kit.locale) });
  },
  batch: (_p, d, kit) => {
    const rows = d.rows ?? [],
      n = (outcome: string) => cellIn(rows.filter((r) => r.outcome === outcome).length, undefined, kit.locale);
    return [
      wordWith(kit.words.batch.ok, { count: n('ok') }),
      wordWith(kit.words.batch.failed, { count: n('failed') }),
    ].join(' · ');
  },
  notice: (_p, d, kit) => {
    // the most severe notice (the first of those as severe): its level in the view's words, its text, its area and
    // when it begins
    const worst = (d.rows ?? []).reduce<Row | undefined>(
      (a, r) => (!a || severity(r.__level) > severity(a.__level) ? r : a),
      undefined,
    );
    if (!worst) return undefined;
    const w = kit.words.summary,
      said = (role: string) => {
        const f = roleOf(d, role);
        return f ? asText(worst[f] ?? '').trim() : '';
      };
    const level = LEVELS.find((l) => l === worst.__level),
      from = said('from');
    return [
      level ? w[level] : '',
      firstLine(said('text')),
      said('area'),
      from ? wordWith(w.from, { when: whenIn(from, kit.locale, kit.timeZone) }) : '',
    ]
      .filter(Boolean)
      .join(' · ');
  },
  map: (_p, d, kit) => {
    const rows = d.rows ?? [],
      label = roleOf(d, 'label'),
      w = kit.words.summary;
    const labels = label ? rows.map((r) => asText(r[label] ?? '').trim()).filter(Boolean) : [];
    if (rows.length === 1) return ellipsis(labels[0] ?? '', 100);
    return [counted(kit, rows.length, w.places, w.place), ellipsis(labels.join(', '), 80)].filter(Boolean).join(' · ');
  },
  document: (_p, d) => {
    const heading = roleOf(d, 'heading') ?? 'heading';
    const first = (d.rows ?? []).map((r) => r[heading]).find((h) => typeof h === 'string' && h.trim() !== '');
    return typeof first === 'string' ? firstLine(first) : '';
  },
};

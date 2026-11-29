// The notice block: something the person should know (a closure, a change of plan, a warning), one strip per row,
// coloured by its level (notice, warning or critical, levels.ts; anything else is a plain note), with when it is from
// and to and the area it is for. Its rows' fields are found by their roles. A view of notices alone is drawn as a
// strip, without a title bar, and never fullscreen (view-summary.ts).
import { block, needOne } from './block-kit.js';
import { asText } from './format.js';
import { levelOf } from './levels.js';
import { BLOCK_LINES } from './block-lines.js';

export const NOTICE = block({
  name: 'notice',
  component: 'VNotice',
  about:
    'a notice: something the person should know (a closure, a change of plan, a warning), one strip per row, coloured by its level (notice, warning or critical; anything else is a plain note), with from, to and the area it is for. A view of notices alone is a strip, never fullscreen',
  roles: {
    text: /^(text|title|headline|message|description|summary|name)$/i,
    level: /^(level|severity|priority)$/i,
    from: /^(from|start|starts|begins?)$/i,
    to: /^(to|until|end|ends|expires)$/i,
    area: /^(area|region|place|location)$/i,
  },
  rows: (rows, _p, m) => rows.map((r) => ({ ...r, __level: levelOf(m.level ? r[m.level] : undefined) ?? 'note' })),
  check: (rows, _p, m) => needOne(m, ['text', 'level'], 'a notice', rows),
  derived: ['__level'],
  words: (w) => ({ ...w.notice }),
  size: 'notice',
  account: (rows) => ({
    notices: rows.length,
    levels: Object.fromEntries(
      rows.reduce(
        (a, r) => a.set(asText(r.__level ?? 'note'), (a.get(asText(r.__level ?? 'note')) ?? 0) + 1),
        new Map<string, number>(),
      ),
    ),
  }),
  summary: BLOCK_LINES.notice,
});

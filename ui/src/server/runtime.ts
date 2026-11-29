import type { McpServer } from '@modelcontextprotocol/server';
import { anyAppsOn } from '../apps.js';
import { BLOCKS } from '../blocks.js';
import { offeredKinds, showViewSchema } from '../card-schema.js';
import { CARDS } from '../cards.js';
import { checkTemplate, type Template } from '../templates.js';
import { CHECKS, type FieldCheck, isCheck } from '../field-values.js';
import type { Vocabulary } from '../format.js';
import { type Binding, formBinding, type Operation, type Words, WORDS } from '../operations.js';
import type { startPageHost } from '../pages.js';
import { REMINDER_WORDS, type ReminderWords } from '../reminders.js';
import { VIEW_WORDS, viewWordsOver } from '../view-words.js';
import type { UiServerOptions } from './contracts.js';

export type ServerRuntime = ReturnType<typeof configureServer> & {
  host: Awaited<ReturnType<typeof startPageHost>>;
};
export type Endpoints = Map<string, () => McpServer>;

export function configureServer(options: UiServerOptions) {
  const operations: Operation[] = [...(options.operations ?? [])];
  const offered = [
    ...(options.blocks === false
      ? []
      : BLOCKS.filter((b) => !Array.isArray(options.blocks) || options.blocks.includes(b.name))),
    ...(options.cards ?? []),
  ];
  const cards = new Map(offered.map((c) => [c.name, c]));
  const showView = showViewSchema(offered, { kinds: options.kinds, apps: anyAppsOn(options.apps) });
  const showViewPlain = showView.omit({ browser: true }); // a window without browser pages
  const kinds = offeredKinds({ kinds: options.kinds, apps: anyAppsOn(options.apps) });
  const words: Words = { ...WORDS, ...options.words };
  const viewWords = viewWordsOver(VIEW_WORDS, options.viewWords);
  const bindings: Record<string, Binding> = { form: formBinding, ...options.bindings };
  const waitMs = options.waitMs ?? 45_000; // under a minute: what MCP clients commonly give a tool call before they give up
  const format = {
    locale: options.locale ?? 'en-GB',
    timeZone: options.timeZone ?? Intl.DateTimeFormat().resolvedOptions().timeZone ?? 'UTC',
  };

  const reminders = typeof options.reminders === 'object' ? options.reminders : {};
  const reminderWords: ReminderWords = { ...REMINDER_WORDS, ...reminders.words };
  const reminderLimit = reminders.max ?? 20; // the model's, set and not yet due, at most
  const templates = registered(
    options.templates,
    new Set([...CARDS, ...cards.keys()]),
    operations.map((o) => o.name),
  );
  const checks = checksGiven(options.checks, operations);
  const vocabulary = vocabularyGiven(options.vocabulary);

  return {
    options,
    operations,
    cards,
    showView,
    showViewPlain,
    kinds,
    words,
    viewWords,
    bindings,
    waitMs,
    format,
    reminderWords,
    reminderLimit,
    pageCheckCount: 0,
    templates,
    checks,
    vocabulary,
  };
}

/** The host's own checks, each a test and what it says, and every field of its operations whose check names one that
 *  is neither the system's nor the host's refused at start. */
function checksGiven(
  given: Record<string, FieldCheck> | undefined,
  operations: Operation[],
): Readonly<Record<string, FieldCheck>> {
  const checks = { ...given };
  for (const [name, c] of Object.entries(checks))
    if (typeof c?.test !== 'function' || typeof c.says !== 'string' || !c.says)
      throw new Error(`checks: ${name} needs test (a function) and says (what the person is told)`);
  for (const op of operations)
    for (const [k, f] of Object.entries((op.ask && typeof op.ask === 'object' ? op.ask.fields : undefined) ?? {}))
      // a form made for each input is checked as it is answered
      if (f.check && !isCheck(f.check) && !Object.hasOwn(checks, f.check))
        throw new Error(
          `operation ${op.name}: field ${k}'s check "${f.check}" is none of ${[...CHECKS, ...Object.keys(checks)].join(', ')}`,
        );
  return checks;
}

/** The host's own words for its data, each a word in lower case (NFC), or the start stops, with why; none when it
 *  gives none. */
function vocabularyGiven(given: Vocabulary | undefined): Vocabulary | undefined {
  if (given === undefined) return undefined;
  const words = (key: 'asWritten' | 'done') => {
    const list: unknown = given[key] ?? [];
    if (!Array.isArray(list) || list.some((w) => typeof w !== 'string' || !w.trim()))
      throw new Error(`vocabulary: ${key} must be a list of words`);
    return [...new Set(list.map((w: string) => w.trim().normalize('NFC').toLowerCase()))];
  };
  const asWritten = words('asWritten'),
    done = words('done');
  return { ...(asWritten.length ? { asWritten } : {}), ...(done.length ? { done } : {}) };
}

/** The templates a host registers when it starts, each checked as a template file is (the cards and operations it
 *  names, its slots): one that does not fit stops the start, with why. Each by its name. */
function registered(given: unknown[] | undefined, cards: Set<string>, operations: string[]): Map<string, Template> {
  const out = new Map<string, Template>();
  for (const raw of given ?? []) {
    const checked = checkTemplate(raw, { cards, operations });
    const named = (raw as { name?: unknown } | null)?.name;
    if (!checked.template)
      throw new Error(
        `templates: ${typeof named === 'string' ? named : 'a template'} does not fit: ${checked.problems.join('; ')}`,
      );
    if (out.has(checked.template.name)) throw new Error(`templates: two are named "${checked.template.name}"`);
    out.set(checked.template.name, checked.template);
  }
  return out;
}

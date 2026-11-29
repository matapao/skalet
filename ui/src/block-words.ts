// What the blocks say of their rows, drawn in the window: part of the words a view is drawn in (view-words.ts). A word
// with a slot in braces ({count}) gets its value there as the window draws it: a number or a date as the view's locale
// writes it. A host's own word keeps the same slots. No imports: the blocks in the window read these too.

/** An invoice or a receipt (the money block): the labels of its head and its lines, its totals, and whether the
 *  document's own total is what its lines add up to. */
export type MoneyWords = {
  number: string;
  customer: string;
  date: string;
  due: string;
  currency: string; // its head: "Number", "Customer", …
  description: string;
  quantity: string;
  price: string;
  amount: string; // its lines' columns
  total: string; // "Total", before its lines' sum
  agrees: string; // "the document's own total, {stated}, is what its lines add up to"
  differs: string; // "the document says {stated}; its lines add up to {total}"
};
/** The events block: free time between events, what it says with nothing to show, and an event a plan moved. */
export type EventWords = {
  free: string; // "free {time}": the time, in hours and minutes
  hours: string; // "{hours} h"
  minutes: string; // "{minutes} min"
  none: string; // "No events."
  noFree: string; // no free time of the length asked for
  moved: string; // "moved from {time}": an event a plan moved, from when it was
  overlaps: string; // "overlaps {events}": the events a moved one now overlaps
};
/** The notice block: a notice by its level, and when it is from and to. */
export type NoticeWords = {
  notice: string;
  warning: string;
  critical: string; // "Warning"
  from: string; // "from {when}"
  until: string; // "until {when}"
};
/** The batch block: how many calls went how, of all of them. */
export type BatchWords = {
  ok: string; // "{count} ok"
  failed: string; // "{count} failed"
  missing: string; // "{count} missing": a call whose result is not there
  of: string; // "of {count}"
};
/** The map block: how its places were drawn. */
export type MapWords = {
  drawn: string; // "Positions drawn by the system; no map tiles."
  label: string; // "Map", for assistive technology
  none: string; // "(none)": the places of no group, in the legend
};
/** The tasks block: when a task is due. */
export type TaskWords = {
  due: string; // "due {date}"
  noState: string; // "(no state)": the column of tasks with none
};
/** The slides block: its buttons, for assistive technology. */
export type SlideWords = { previous: string; next: string }; // "Previous slide", "Next slide"
/** The signature block: who signed what ("Kari Nordmann signed Quote Q-17"). */
export type SignatureWords = { signed: string }; // "signed"
/** The diagram block: what it is, for assistive technology. */
export type DiagramWords = { label: string }; // "Diagram"
/** A pdf panel: the page in view of how many, and why a PDF is not shown. */
export type PdfWords = {
  page: string; // "page {at} of {of}"
  loading: string; // "Loading the PDF…"
  locked: string; // a PDF protected by a password
  unreadable: string; // "This PDF could not be read: {why}"
};
/** A sheet of a workbook: its booleans, as Excel writes them in the language, and its list of tabs. */
export type SheetWords = {
  true: string; // "TRUE"
  false: string; // "FALSE"
  sheets: string; // "Sheets": what the tabs of a workbook's sheets are called, for assistive technology
};
/** A document read from a file: what its table of contents is headed, and that only its start is shown. */
export type DocumentWords = {
  contents: string; // "Contents"
  cut: string; // "Only its start is shown.": a file longer than a document draws
};
export type BlockWords = {
  money: MoneyWords;
  events: EventWords;
  notice: NoticeWords;
  batch: BatchWords;
  map: MapWords;
  tasks: TaskWords;
  pdf: PdfWords;
  sheet: SheetWords;
  document: DocumentWords;
  slides: SlideWords;
  signature: SignatureWords;
  diagram: DiagramWords;
};

export const BLOCK_WORDS: BlockWords = {
  money: {
    number: 'Number',
    customer: 'Customer',
    date: 'Date',
    due: 'Due',
    currency: 'Currency',
    description: 'Description',
    quantity: 'Quantity',
    price: 'Price',
    amount: 'Amount',
    total: 'Total',
    agrees: "the document's own total, {stated}, is what its lines add up to",
    differs: 'the document says {stated}; its lines add up to {total}',
  },
  events: {
    free: 'free {time}',
    hours: '{hours} h',
    minutes: '{minutes} min',
    none: 'No events.',
    noFree: 'No free time of that length in that range.',
    moved: 'moved from {time}',
    overlaps: 'overlaps {events}',
  },
  notice: { notice: 'Notice', warning: 'Warning', critical: 'Critical', from: 'from {when}', until: 'until {when}' },
  batch: { ok: '{count} ok', failed: '{count} failed', missing: '{count} missing', of: 'of {count}' },
  map: { drawn: 'Positions drawn by the system; no map tiles.', label: 'Map', none: '(none)' },
  tasks: { due: 'due {date}', noState: '(no state)' },
  pdf: {
    page: 'page {at} of {of}',
    loading: 'Loading the PDF…',
    locked: 'This PDF is protected by a password, so it is not shown.',
    unreadable: 'This PDF could not be read: {why}',
  },
  sheet: { true: 'TRUE', false: 'FALSE', sheets: 'Sheets' },
  document: { contents: 'Contents', cut: 'Only its start is shown.' },
  slides: { previous: 'Previous slide', next: 'Next slide' },
  signature: { signed: 'signed' },
  diagram: { label: 'Diagram' },
};

/** A word with its slots filled: "{count} ok" with count "4" is "4 ok". A slot with no value is left as it is. */
export const wordWith = (word: string, values: Record<string, string>): string =>
  word.replace(/\{(\w+)\}/g, (slot, name: string) => values[name] ?? slot);

/** A block's words as the window gets them: each one the surface gives, and the English one for each it does not. */
export function wordsGiven<T extends Record<string, string>>(given: unknown, english: T): T {
  const words = (given && typeof given === 'object' ? given : {}) as Record<string, unknown>;
  return Object.fromEntries(
    Object.entries(english).map(([k, word]) => [k, typeof words[k] === 'string' ? words[k] : word]),
  ) as T;
}

// A host can draw a resolved view with its own components and still share the UI's state and actions.
import { kindOf } from './card-kinds/registry.js';
import {
  MAX_ROWS,
  panelTitle,
  panelsOf,
  recordFields,
  shownFields,
  type CardDef,
  type PanelSpec,
  type Resolved,
  type ViewSpec,
} from './cards.js';
import { hookHint, inputsHint, sortHint, stepHint, suggestHint, type ActionHint } from './action-hints.js';
import { hookWords } from './gates.js';
import type { ViewWords } from './view-words.js';
import { panelSummaryOf, type PanelSummary, type SummaryKit } from './panel-summary.js';
import type { Row } from './results.js';
import { shownPanels, viewSize, waitsForPerson, type ViewChange, type ViewSize } from './view-summary.js';

export type PanelPresentation = {
  id: string;
  card: string;
  title?: string;
  state: 'ready' | 'waiting' | 'error';
  message?: string;
  fields?: string[];
  rows?: Row[];
  availableRows?: number;
  record?: Row;
  value?: unknown;
  text?: string;
  sort?: string;
  selected?: string | number;
  /** Where its data came from: the result or answer (its id, and where in it), how it was seen; for a result, the
   *  server and tool that made it, when it was fetched (ISO 8601) and its digest, where the store says. */
  source?: {
    id: string;
    pointer: string;
    fidelity: string;
    server?: string;
    tool?: string;
    at?: string;
    digest?: string;
  };
  inputs?: Record<string, number>;
  typed?: boolean;
  label?: string;
  newer?: string;
  follows?: string;
  chart?: { x: string; y: string[] };
  media?: Resolved['media'];
  marks?: Row[];
  gallery?: Resolved['gallery']; // a gallery's pictures and videos, in order
  /** A page's or an app's frame; a static page runs nothing, and its frame is drawn with sandbox="". */
  frame?: { kind: 'page' | 'app'; url: string; height: number; static?: true };
  props?: Record<string, unknown>;
  /** A waiting panel's result the host could not read again: the person's Try again, as the UI's own panel sends it
   *  through the window's events, { type: 'action', view: name, name: again.event, context: again.context }. */
  again?: { event: 'try_again'; context: { panel: string } };
  /** What its card says: its kind, its title, one line of what it holds in the view's words and locale, and a picture
   *  where one says more (panel-summary.ts). */
  summary: PanelSummary;
  /** How the person sorts its rows by each of its fields, as the UI's own table head does (action-hints.ts). */
  sorts?: Record<string, ActionHint>;
  /** Other panels follow the row picked in it: a host sends { type: 'view', view, action: 'select', panel: id, from: row }. */
  picks?: true;
  /** How the person computes its values again with inputs of their own: each input's value added under `in:<name>`. */
  recompute?: ActionHint;
};

export type ViewPresentation = {
  name: string;
  title: string;
  subtitle?: string;
  seq: number;
  panels: PanelPresentation[];
  tabs?: { title: string; panels: string[] }[];
  /** A view shown a step at a time: the step shown, of how many, and how the person goes on or back. */
  step?: { at: number; of: number; next?: ActionHint; back?: ActionHint };
  /** A view drilled into (a bar or a group's row opened in place): the titles from the view down to what is shown. */
  path?: string[];
  /** The way back up one step, as the UI's own head sends it: a host's own back control sends this action through the
   *  window's events, { type: 'action', view: name, name: back.event, context: back.context }. */
  back?: { event: 'drill_back'; context: { depth: number } };
  /** Who changed the view last, and when: the model showing it or acting in it, or the person acting in it; so a host
   *  can show what this turn made apart from what came before. */
  changed: ViewChange;
  /** It waits for the person (a call that failed, or a card that says it waits): draw it whole, never as a card. */
  waits?: true;
  /** small: never drawn fullscreen (a kpi, a short record, a line of text); notice: notices alone, drawn as a strip. */
  size?: ViewSize;
  /** What the person may take next, as the UI's own surface offers it: each suggestion, by whom, and how it is taken. */
  suggestions?: { label: string; by: 'model' | 'system' | 'template'; take: ActionHint }[];
  /** What the view does by itself (its hooks): each in the view's words, whether it is on, and how its job is turned on
   *  or off, where the person may. */
  hooks?: { does: string; state: 'system' | 'on' | 'off' | 'idle' | 'unavailable'; switch?: ActionHint }[];
};
/** What a view's presentation is written with besides its data: the view's locale, time zone and words, and who
 *  changed it last (now, by the model, when not given). */
export type PresentationKit = Omit<SummaryKit, 'title'> & { changed?: ViewChange };

const project = (row: Row, fields: string[]): Row =>
  Object.fromEntries(fields.filter((field) => Object.hasOwn(row, field)).map((field) => [field, row[field]]));

function panelOf(
  p: PanelSpec,
  d: Resolved,
  cards: ReadonlyMap<string, CardDef>,
  kit: SummaryKit & { picks?: ReadonlySet<string> },
): PanelPresentation {
  const def = cards.get(p.card);
  const kind = kindOf(p.card, cards);
  const base = {
    id: p.id,
    card: d.waiting?.card ?? p.card,
    ...(p.title === undefined ? {} : { title: p.title }),
    summary: panelSummaryOf(p, d, { ...kit, cards }),
  };
  if (d.failed !== undefined) return { ...base, state: 'error', message: d.failed };
  if (d.waiting) {
    const again = d.waiting.again ? { again: { event: 'try_again' as const, context: { panel: p.id } } } : {}; // as a2ui.ts draws it
    return { ...base, state: 'waiting', message: d.waiting.for, ...again };
  }

  const result: PanelPresentation = { ...base, state: 'ready' };
  const props = kind?.props?.(p, d);
  if (d.rows && d.value === undefined) {
    // the rows a value is worked out over are not what it shows
    const rows = d.rows.slice(0, kind?.maxRows ?? MAX_ROWS);
    const fields = kind?.presentFields ? kind.presentFields(rows, p, d) : shownFields(p, d.rows, def);
    if (fields.length) result.fields = fields;
    result.rows = kind?.presentFields || fields.length ? rows.map((row) => project(row, fields)) : rows;
    result.availableRows = d.rows.length;
  }
  if (d.record) {
    const fields = recordFields(p, d.record);
    result.fields = fields;
    result.record = project(d.record, fields);
  }
  if (d.value !== undefined) result.value = d.value;
  if (d.text !== undefined) result.text = d.text;
  if (p.sort !== undefined) result.sort = p.sort;
  if (p.selected !== undefined) result.selected = p.selected;
  if (d.src) {
    const { id, pointer, fidelity, server, tool, at, digest } = d.src;
    result.source = {
      id,
      pointer,
      fidelity,
      ...(server ? { server, tool } : {}),
      ...(at ? { at } : {}),
      ...(digest ? { digest } : {}),
    };
  }
  if (d.inputs) result.inputs = d.inputs;
  if (d.typed) result.typed = true;
  if (d.label) result.label = d.label;
  if (d.newer) result.newer = d.newer;
  if (d.follows) result.follows = d.follows;
  if (result.rows && result.fields?.length)
    result.sorts = Object.fromEntries(result.fields.map((f) => [f, sortHint(p.id, f)]));
  if (kit.picks?.has(p.id)) result.picks = true;
  if (d.inputs) result.recompute = inputsHint(p.id);
  kind?.present?.(result, p, d);
  if (d.media) result.media = d.media;
  if (d.marks) result.marks = d.marks.map((mark) => project(mark, ['x', 'y', 'w', 'h', 'start', 'end', 'label']));
  if (d.gallery) result.gallery = d.gallery;
  if (d.page)
    result.frame = {
      kind: 'page',
      url: d.page.url,
      height: d.page.height,
      ...(d.page.static ? { static: true as const } : {}),
    };
  if (d.app) result.frame = { kind: 'app', url: d.app.url, height: d.app.height };
  if (props) result.props = props;
  return result;
}

/** The view's hooks as the person reads them, and the switch of each job they may turn on or off. */
function hooksOf(spec: ViewSpec, words: ViewWords): NonNullable<ViewPresentation['hooks']> {
  return (spec.hooks ?? []).map((h, i) => {
    const state = spec.hookStates?.[i] ?? 'system';
    return {
      does: hookWords(h, (id) => panelTitle(spec, id), words.hook),
      state,
      ...(state === 'on' || state === 'off' ? { switch: hookHint(i, state === 'off') } : {}),
    };
  });
}

export function presentationOf(
  spec: ViewSpec,
  data: Record<string, Resolved>,
  seq: number,
  cards: ReadonlyMap<string, CardDef>,
  kit: PresentationKit,
): ViewPresentation {
  const panels = shownPanels(spec),
    { changed, ...words } = kit,
    size = viewSize(spec, data);
  const picks = new Set(
    panelsOf(spec).flatMap((p) => {
      const of = (p.detail as { of?: unknown } | undefined)?.of;
      return typeof of === 'string' ? [of] : [];
    }),
  );
  const result: ViewPresentation = {
    name: spec.name,
    title: spec.title,
    seq,
    panels: panels.map((p) => panelOf(p, data[p.id], cards, { ...words, title: spec.title, picks })),
    changed: changed ?? { by: 'model', at: new Date(kit.now ?? Date.now()).toISOString() },
    ...(panels.some((p) => waitsForPerson(p, data[p.id])) ? { waits: true as const } : {}),
    ...(size ? { size } : {}),
    ...(spec.subtitle === undefined ? {} : { subtitle: spec.subtitle }),
    ...(spec.tabs ? { tabs: spec.tabs.map((tab) => ({ title: tab.title, panels: tab.panels.map((p) => p.id) })) } : {}),
    ...(spec.step
      ? {
          step: {
            ...spec.step,
            ...(spec.step.at < spec.step.of ? { next: stepHint(spec.step.at + 1) } : {}),
            ...(spec.step.at > 1 ? { back: stepHint(spec.step.at - 1) } : {}),
          },
        }
      : {}),
    ...(spec.suggestions?.length
      ? {
          suggestions: spec.suggestions
            .slice(0, 6)
            .map((sg, i) => ({ label: sg.label, by: sg.by ?? 'model', take: suggestHint(i, sg.label, sg.prompt) })),
        }
      : {}),
    ...(spec.hooks?.length ? { hooks: hooksOf(spec, words.words) } : {}),
    ...(spec.path && spec.path.length > 1
      ? { path: spec.path, back: { event: 'drill_back' as const, context: { depth: spec.path.length - 1 } } }
      : {}), // as a2ui.ts draws the head
  };
  // A host's renderer must not be able to mutate the resolved data used by MCP actions and accounts.
  return structuredClone(result);
}

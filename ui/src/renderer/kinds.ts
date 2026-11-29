// The built-in cards as components of their own, for a window that says it has them (capabilitiesOf): a kpi, a table,
// a list, a timeline, a record and a text, each drawn by one element from its rows or values, which a host may draw its
// own way (drawKind). Each part that holds a value is marked with the component and the row it stands for (data-ui-
// part, data-ui-path), as A2UI's own elements say theirs, so the window reads it back and points at it the same.
import { css, html, nothing, unsafeCSS, type CSSResultGroup } from 'lit';
import { KIND_COMPONENTS, type KindName } from '../capabilities.js';
import { defineComponent, type UiComponent } from './define.js';
import { sendBlockAction } from './dom.js';
import { captionSize, rhythm, space } from './metrics.js';

type Lines = { rows: { label: string; meta: string }[]; panel: string; part: string };
/** What each built-in card's component is drawn with: its values as the window writes them (in the view's locale), the
 *  panel's id (for its actions and marks) and its part (the prefix of its parts' ids, for what is read back). */
export type KindProps = {
  kpi: { value: string; panel: string };
  table: {
    rows: Record<string, string>[];
    table: { fields: string[]; weights: number[] };
    sort: string;
    panel: string;
    part: string;
  };
  list: Lines;
  timeline: Lines;
  record: { record: Record<string, string>; fields: string[]; panel: string; part: string };
  text: { text: string; panel: string };
};
const PROPS = {
  kpi: { value: 'string', panel: 'string' },
  table: { rows: 'value', table: 'value', sort: 'string', panel: 'string', part: 'string' },
  list: { rows: 'value', panel: 'string', part: 'string' },
  timeline: { rows: 'value', panel: 'string', part: 'string' },
  record: { record: 'value', fields: 'value', panel: 'string', part: 'string' },
  text: { text: 'string', panel: 'string' },
} as const satisfies Record<KindName, Parameters<typeof defineComponent>[0]['props']>;

/** A host's own drawing of a built-in card: its element's tag and how it draws the card's props. Give it with the
 *  window's components (and to capabilitiesOf): every view draws that card with it. */
export function drawKind<K extends KindName>(
  kind: K,
  o: { tag: string; render: (props: KindProps[K], element: HTMLElement) => unknown; styles?: CSSResultGroup },
): UiComponent {
  return defineComponent({
    name: KIND_COMPONENTS[kind],
    tag: o.tag,
    props: PROPS[kind],
    render: (p, element) => o.render(p as unknown as KindProps[K], element),
    ...(o.styles ? { styles: o.styles } : {}),
  });
}

/** A part that holds a value, marked as the component and row it stands for. */
const part = (id: string, path: string | undefined, value: string, cls: string) =>
  html`<span class=${cls} data-ui-part=${id} data-ui-path=${path ?? nothing}>${value}</span>`;
const rowPath = (part: string, i: number) => `/panels/${part}/rows/${i}`;
/** How a column's head says it sorts the rows: up, down, or not at all. */
const arrowOf = (field: string, sort: string) => {
  const [sorted, dir] = sort.split(/\s+/);
  if (sorted !== field) return '';
  return /desc/i.test(dir ?? '') ? ' ↓' : ' ↑';
};
const LINES = css`.vk-lines { display: grid; gap: ${unsafeCSS(rhythm(6))}; } .vk-line { display: flex; flex-direction: column; }`;

/** A table wider than this, unless the window says another (--ui-narrow), draws a line per row when it has more
 *  than three columns: its first field above the rest. */
const NARROW = 520;
const narrowAt = (element: HTMLElement) =>
  Number.parseFloat(getComputedStyle(element).getPropertyValue('--ui-narrow')) || NARROW;
const watched = new WeakSet<HTMLElement>();
/** Whether the element is narrow now; it is drawn again whenever that changes. */
function isNarrow(element: HTMLElement & { requestUpdate?: () => void }): boolean {
  if (!watched.has(element) && typeof ResizeObserver === 'function') {
    watched.add(element);
    let was: boolean | undefined;
    new ResizeObserver(() => {
      const now = element.clientWidth < narrowAt(element);
      if (was !== undefined && now !== was) element.requestUpdate?.();
      was = now;
    }).observe(element);
  }
  return element.clientWidth > 0 && element.clientWidth < narrowAt(element);
}

const VKpi = drawKind('kpi', {
  tag: 'ui-kpi',
  render: (p) => html`<span class="a2ui-text a2ui-text-h2" data-panel=${p.panel}>${p.value ?? ''}</span>`,
});
const VText = drawKind('text', {
  tag: 'ui-text',
  render: (p) => html`<span class="a2ui-text a2ui-text-body">${p.text ?? ''}</span>`,
});

function lines(p: Lines) {
  const rows = Array.isArray(p.rows) ? p.rows : [];
  return html`<div class="vk-lines">${rows.map(
    (r, i) =>
      html`<div class="vk-line" data-panel=${p.panel} data-row=${i}>${
        r.meta ? part(`${p.part}__meta`, rowPath(p.part, i), r.meta, 'a2ui-text a2ui-text-caption') : nothing
      }${part(`${p.part}__label`, rowPath(p.part, i), r.label, 'a2ui-text a2ui-text-body')}</div>`,
  )}</div>`;
}
const VList = drawKind('list', { tag: 'ui-list', render: lines, styles: LINES });
const VTimeline = drawKind('timeline', { tag: 'ui-timeline', render: lines, styles: LINES });

const VRecord = drawKind('record', {
  tag: 'ui-record',
  render: (p) => {
    const fields = Array.isArray(p.fields) ? p.fields : [],
      values = p.record ?? {};
    return html`<div class="vk-record">${fields.map(
      (f, i) =>
        html`<div class="vk-field" data-panel=${p.panel} data-field=${i}><span class="a2ui-text a2ui-text-caption">${f}</span>${part(
          `${p.part}__v${i}`,
          undefined,
          values[`f${i}`] ?? '',
          'a2ui-text',
        )}</div>`,
    )}</div>`;
  },
  styles: css`.vk-record { display: grid; gap: ${unsafeCSS(rhythm(4))}; } .vk-field { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 3fr); gap: ${unsafeCSS(space(8))}; }`,
});

const VTable = drawKind('table', {
  tag: 'ui-table',
  render: (p, element) => {
    const rows = Array.isArray(p.rows) ? p.rows : [],
      fields = p.table?.fields ?? [],
      weights = p.table?.weights ?? [];
    const cells = (r: Record<string, string>, i: number) =>
      fields.map((_, c) => part(`${p.part}__c${c}`, rowPath(p.part, i), r[`c${c}`] ?? '', 'a2ui-text'));
    if (fields.length > 3 && isNarrow(element))
      // a line per row: its first field, the rest beneath
      return html`<div class="vk-lines">${rows.map((r, i) => {
        const [first, ...rest] = cells(r, i);
        return html`<div class="vk-line" data-panel=${p.panel} data-row=${i}><div class="a2ui-text-body">${first}</div><div class="a2ui-text a2ui-text-caption">${rest.map(
          (c, k) => html`${k ? ' · ' : ''}${fields[k + 1]}: ${c}`,
        )}</div></div>`;
      })}</div>`;
    const columns = fields.map((_, c) => `minmax(0, ${weights[c] ?? 1}fr)`).join(' ');
    const sort = (e: Event, field: string) =>
      sendBlockAction(e.currentTarget as HTMLElement, { type: 'view', action: 'sort', panel: p.panel, field });
    return html`<div class="vk-table" role="table" style=${`--vk-columns:${columns}`}><div class="vk-row vk-head" role="row">${fields.map(
      (f) =>
        html`<button role="columnheader" class="vk-sort" @click=${(e: Event) => sort(e, f)}>${f}${arrowOf(f, String(p.sort ?? ''))}</button>`,
    )}</div>${rows.map(
      (r, i) => html`<div class="vk-row" role="row" data-panel=${p.panel} data-row=${i}>${cells(r, i)}</div>`,
    )}</div>`;
  },
  styles: css`
    .vk-lines { display: grid; gap: ${unsafeCSS(rhythm(6))}; } .vk-line { display: flex; flex-direction: column; }
    .vk-table { display: grid; gap: 2px 0; }
    .vk-row { display: grid; grid-template-columns: var(--vk-columns); gap: ${unsafeCSS(rhythm(2))} ${unsafeCSS(space(8))}; align-items: baseline; }
    .vk-sort { all: unset; cursor: pointer; font-size: ${unsafeCSS(captionSize(12))}; color: var(--v-muted, #6b6b6b); }
    .vk-sort:focus-visible { outline: 2px solid var(--v-accent, #2f6fde); }`,
});

/** The UI's own drawing of each built-in card, which a window that names them draws with. */
export const KIND_DEFAULTS: UiComponent[] = [VKpi, VTable, VList, VTimeline, VRecord, VText];

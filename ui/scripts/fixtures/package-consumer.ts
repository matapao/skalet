// An independent browser consumer of the packed SDK, type-checked strictly and run in Chromium (test-package.mjs).
//
// From 0.1 to 0.2, what a host changes (and what it may take up):
// - Mail: the message block shows mail and sends none. onSendMessage, messageSending, onMessageAction, messagesChanged,
//   settleDraft, MessageDraft, SendResult, DRAFT_LIMITS, the message window event and the view's message words go; a
//   host sends a mail as any change, through an operation of its own whose ask shows it. Checkpoints keep no drafts.
// - Calendars: an events panel's forecast, warnings and tasks go; it takes days (a label, lines, a level on a day) and
//   bands (a label and a level over days), from the host's data.
// - Levels: a notice, a day and a band are notice, warning or critical (yellow, orange and red are still read), drawn
//   as vb-level-notice, vb-level-warning and vb-level-critical; a strip is a vb-banner, a calendar's bands vb-bands.
// - Decisions: the decision block, record_decision and startUi's decisions go: a record card and an operation of
//   the host's cover them.
// - Checks: orgnr goes; a host registers its own (startUi's checks: { orgnr: { test, says } }).
// - Money: a total is its lines added up, checked against the document's own; a tax is a line of its own (the vat role,
//   totals.lines and totals.vat go). A head's usual fields are read by their English names.
// - Words read in English by themselves: a host names its own language's (startUi's vocabulary: asWritten for the
//   endings of names whose numbers are written as they are, done for a task's done states).
// - Words: the view's words lose rain, wind, due, span, the colour levels, to, noSubject, sent, lines, vat, decision
//   and message, and gain notice, warning and critical.
// - What it may take up: onSurface and ui.surfaces() (a view as a stream of A2UI messages), ShellHandle.surface and
//   surfaceViews, growing results (partial, append, ui.result), WindowEvent and routeBlockActions, drawSurface's
//   teardown, resultFromMcp, the renderer's capabilities and drawKind, THEME_TOKENS and STABLE, the shell's chrome,
//   layout and height, <ui-view> and <ui-panel> (defineUiElements), the presentation's hints, templates and
//   checks at start, and a card's own summary, prompt, preview and waits.
import {
  defineUiElements,
  drawKind,
  mountWorkspace,
  STABLE,
  surfaceViews,
  THEME_TOKENS,
  type WindowEvent,
} from '@skalet/ui';
import { browserPane } from '@skalet/ui/renderer/browser';
import { terminalPane } from '@skalet/ui/renderer/terminal';
import { playwrightDriver } from '@skalet/ui/playwright';
import { DynamicStringSchema } from '@a2ui/web_core/v0_9';

export async function check() {
  for (const factory of [browserPane, terminalPane, playwrightDriver, drawKind, surfaceViews]) {
    if (typeof factory !== 'function') throw new Error('A public SDK entry point is missing');
  }
  const workspace = mountWorkspace(document.body);
  const mounted = workspace.views.isConnected;
  workspace.destroy();

  // A host extending the shared catalog uses the same parser as the UI's renderer.
  let visited = 0;
  const schema = DynamicStringSchema.transform((value) => {
    visited++;
    return value;
  })
    .array()
    .max(1);
  const valid = schema.safeParse(['item']).success;
  const overLimit = (await schema.safeParseAsync(['one', 'two'])).success;

  // 0.2's building blocks: the elements a host puts anywhere, the tokens it styles by, the events it sends back
  defineUiElements();
  const asked: WindowEvent[] = [];
  const views = surfaceViews({ resync: (view) => asked.push({ type: 'resync', ...(view ? { view } : {}) }) });
  const blocks = {
    elements: ['ui-view', 'ui-panel'].every((tag) => customElements.get(tag) !== undefined),
    levels: ['--v-level-notice', '--v-level-warning', '--v-level-critical'].every((t) => t in THEME_TOKENS),
    stable: Object.keys(STABLE).length > 0,
    stream: typeof views.apply === 'function' && asked.length === 0,
  };
  return { mounted, valid, overLimit, visited, blocks };
}

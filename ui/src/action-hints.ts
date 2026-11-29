// The actions a view takes from its window, in one place: what the UI's own surface sends when the person presses one of
// its buttons (a2ui.ts), and what a host that draws views itself is told it may send for each (presentation.ts), the
// same shape for both. A host sends a hint as the window's event: { type: 'action', view, name: event, context }.

/** An action a view takes, as the window sends it. */
export type ActionHint<N extends string = string, C extends Record<string, unknown> = Record<string, unknown>> = {
  event: N;
  context: C;
};

/** The person takes a suggestion: its prompt goes into their prompt box, unsent (the host's onSuggest). */
export const suggestHint = (
  n: number,
  label: string,
  prompt: string,
): ActionHint<'suggest', { n: number; label: string; prompt: string }> => ({
  event: 'suggest',
  context: { n, label, prompt },
});
/** The person turns a hook's job on or off. */
export const hookHint = (n: number, on: boolean): ActionHint<'hook', { n: number; on: boolean }> => ({
  event: 'hook',
  context: { n, on },
});
/** The person goes to a step of a view shown a step at a time. */
export const stepHint = (to: number): ActionHint<'step', { to: number }> => ({ event: 'step', context: { to } });
/** The person goes back up from a view drilled into. */
export const backHint = (depth: number): ActionHint<'drill_back', { depth: number }> => ({
  event: 'drill_back',
  context: { depth },
});
/** The person has a result that could not be read again read again now. */
export const againHint = (panel: string): ActionHint<'try_again', { panel: string }> => ({
  event: 'try_again',
  context: { panel },
});
/** The person sorts a panel's rows by a field. */
export const sortHint = (
  panel: string,
  field: string,
): ActionHint<'view_action', { action: 'sort'; panel: string; field: string }> => ({
  event: 'view_action',
  context: { action: 'sort', panel, field },
});
/** The person computes a panel's values again with inputs of their own: each input's value goes under `in:<name>`. */
export const inputsHint = (
  panel: string,
  inputs: Record<string, unknown> = {},
): ActionHint<'set_inputs', Record<string, unknown>> => ({
  event: 'set_inputs',
  context: { panel, ...Object.fromEntries(Object.entries(inputs).map(([k, v]) => [`in:${k}`, v])) },
});

/** A hint as A2UI's action on a button: its event's name and its context. */
export const actionOf = (h: ActionHint) => ({ event: { name: h.event, context: h.context } });

// The composer's tools, as Zirbel's chat has them: who answers the request (a harness through Skalet's engine, or
// Skalet's own rules), the harness's model and reasoning effort, and Stop while a turn runs. The harnesses are what
// the engine offers: each signed in once in the settings; one that isn't is listed, and can't be picked.
import { el } from '../shared/dom.ts';
import { harnesses, type Harness, type Setting } from './assistant.ts';

/** Skalet's own rules: what answers when no harness does. */
export const RULES = 'skalet';
const KEPT = 'skalet.sidebar.harness';

export type Choice = { harness: string; model: string; effort: string };

function fill(select: HTMLSelectElement, setting: Setting | undefined, fallback: string) {
  const options = setting?.options ?? [];
  select.replaceChildren(
    el('option', { value: '' }, fallback),
    ...options.map((option) => el('option', { value: option.value }, option.name)),
  );
  select.hidden = options.length === 0;
}

/** Adds the tools to a composer's row of tools, before its send button. */
export function composerTools(tools: HTMLElement) {
  const harness = el('select', { class: 'tool', 'aria-label': 'Who answers' });
  const model = el('select', { class: 'tool', 'aria-label': 'Model' });
  const effort = el('select', { class: 'tool', 'aria-label': 'Reasoning effort' });
  const stop = el('button', { type: 'button', class: 'composer-stop', 'aria-label': 'Stop', title: 'Stop' }, '■');
  stop.hidden = true;
  tools.prepend(el('div', { class: 'composer-controls' }, harness, model, effort));
  tools.append(stop);
  let offered: Harness[] = [];
  let stopping: (() => void) | null = null;
  stop.addEventListener('click', () => stopping?.());

  function picked() {
    const chosen = offered.find((one) => one.id === harness.value);
    fill(model, chosen?.model, 'Default model');
    fill(effort, chosen?.effort, 'Default effort');
  }
  harness.addEventListener('change', () => {
    localStorage.setItem(KEPT, harness.value);
    picked();
  });

  return {
    /** Asks the engine what it offers, and picks the harness chosen last, else the first one ready. */
    async load() {
      const { harnesses: list, problem } = await harnesses();
      offered = list;
      harness.replaceChildren(
        ...list.map((one) => {
          const option = el(
            'option',
            { value: one.id },
            one.ready ? one.name : one.name + (one.signIn ? ' · sign in in Settings' : ' · not here'),
          );
          option.disabled = !one.ready;
          return option;
        }),
        el('option', { value: RULES }, 'Skalet'),
      );
      const ready = list.filter((one) => one.ready).map((one) => one.id);
      const kept = localStorage.getItem(KEPT);
      harness.value = kept && (kept === RULES || ready.includes(kept)) ? kept : (ready[0] ?? RULES);
      harness.title =
        problem ?? (ready.length ? '' : 'Sign in to Claude Code or Codex in Settings, and they answer here.');
      picked();
    },
    choice: (): Choice => ({ harness: harness.value || RULES, model: model.value, effort: effort.value }),
    /** Shows Stop while a turn runs, which stop ends; null when none does. */
    running(stop_: (() => void) | null) {
      stopping = stop_;
      stop.hidden = !stop_;
      tools.querySelector('.composer-send')?.toggleAttribute('hidden', Boolean(stop_));
    },
  };
}

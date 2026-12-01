// The settings' own controls, which Skalet's sections and the parts' share: a titled group, and a switch that saves.
import { el, showError } from '../shared/dom.ts';

export function group(title: string, ...children: (Node | string | null)[]) {
  return el('section', { class: 'group' }, el('h3', {}, title), ...children);
}

/** A switch that saves one setting at once. It keeps its focus, and turns back when the save fails. */
export function toggle(id: string, label: string, on: boolean, save: (on: boolean) => Promise<unknown>) {
  const input = el('input', { type: 'checkbox', id, role: 'switch' });
  input.checked = on;
  input.addEventListener('change', () => {
    const wanted = input.checked;
    save(wanted).catch((error: unknown) => {
      showError(error);
      input.checked = !wanted;
    });
  });
  return el('label', { class: 'switch', for: id }, el('span', {}, label), input);
}

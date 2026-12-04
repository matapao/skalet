// The same snapshot can open in a window or in a pinned pane. The launcher owns its controls and frame geometry.
import { el } from '../shared/dom.ts';
import type { TaskView } from './views.ts';

export function viewFrames(view: TaskView) {
  const grid = el('div', { class: 'view-grid', 'data-panes': String(view.panes.length) });
  view.panes.forEach((pane) => {
    const frame = el('iframe', { sandbox: 'allow-scripts', referrerpolicy: 'no-referrer', title: pane.title });
    frame.addEventListener('load', () => frame.contentWindow?.postMessage(pane.html, '*'), { once: true });
    frame.src = '/.skalet/view-host';
    grid.append(el('section', {}, view.panes.length > 1 ? el('h3', {}, pane.title) : null, frame));
  });
  return {
    grid,
    close() {
      grid.remove();
    },
    show(on: boolean) {
      grid.hidden = !on;
    },
  };
}

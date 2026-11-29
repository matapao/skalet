// The UI's views as elements a host puts anywhere, from any framework: <ui-view> draws a view and <ui-panel> one
// of its panels. Each draws the view it is given in place (only what changed), in the surface its own width fits, and
// says what the person does in it as a ui-event, whose detail is the window's event (WindowEvent) for the host to
// pass to its session (ui.event). Light DOM: the host's styles and the theme's tokens reach inside.
import { panelView } from '../panel-view.js';
import type { WindowEvent } from '../shell-types.js';
import { drawSurface, type View, type UiComponent } from './surface.js';
import { rootOf, useTheme } from './theme.js';

/** How an element draws its view: the host's components, the width below which it draws the compact surface, whether
 *  it dresses itself in the theme (unless false), and the schemes the host serves pictures from. */
export type ViewElementOptions = {
  components?: UiComponent[];
  compactBelow?: number;
  theme?: boolean;
  sources?: readonly string[];
};

/** Register <ui-view> and <ui-panel>, once (nothing is registered by importing the UI, and the classes are made
 *  only here, where there is a DOM). */
export function defineUiElements(registry: CustomElementRegistry = customElements): void {
  if (registry.get('ui-view') && registry.get('ui-panel')) return;
  class UiViewElement extends HTMLElement {
    #view?: View;
    #options: ViewElementOptions = {};
    #which?: 'wide' | 'compact';
    #undraw?: () => void;
    #watch?: ResizeObserver;
    /** The view to draw, as the session gives it (onView, or surfaceViews from onSurface). */
    get view(): View | undefined {
      return this.#view;
    }
    set view(v: View | undefined) {
      this.#view = v;
      this.draw(true);
    }
    get options(): ViewElementOptions {
      return this.#options;
    }
    set options(o: ViewElementOptions) {
      this.#options = o ?? {};
      this.draw(true);
    }
    connectedCallback(): void {
      this.#watch = new ResizeObserver(() => requestAnimationFrame(() => this.draw(false)));
      this.#watch.observe(this);
      this.draw(true);
    }
    disconnectedCallback(): void {
      this.#watch?.disconnect();
      this.#undraw?.();
      this.#undraw = undefined;
      this.#which = undefined;
    }
    /** The view as this element draws it. */
    protected drawn(): View | undefined {
      return this.#view;
    }
    /** Draw it, in the surface its width fits: again in place when the view changed, or when the width crossed. */
    protected draw(changed: boolean): void {
      const view = this.drawn();
      if (!this.isConnected || !view) return;
      const which = this.clientWidth > 0 && this.clientWidth < (this.#options.compactBelow ?? 600) ? 'compact' : 'wide';
      if (!changed && which === this.#which) return;
      this.#which = which;
      if (this.#options.theme !== false) {
        useTheme(rootOf(this));
        this.classList.add('ui-theme');
      }
      const say = (e: WindowEvent) =>
        this.dispatchEvent(new CustomEvent<WindowEvent>('ui-event', { detail: e, bubbles: true, composed: true }));
      this.#undraw = drawSurface(this, view, which, {
        components: this.#options.components,
        sources: this.#options.sources,
        onEvent: say,
      });
    }
  }

  class UiPanelElement extends UiViewElement {
    static observedAttributes = ['panel', 'heading'];
    /** The panel it draws, by its id in the view; heading: whether it draws the panel's title (unless "false"). */
    get panel(): string {
      return this.getAttribute('panel') ?? '';
    }
    set panel(id: string) {
      this.setAttribute('panel', id);
    }
    attributeChangedCallback(): void {
      this.draw(true);
    }
    protected override drawn(): View | undefined {
      const view = super.drawn();
      return view && panelView(view, this.panel, { title: this.getAttribute('heading') !== 'false' });
    }
  }
  if (!registry.get('ui-view')) registry.define('ui-view', UiViewElement);
  if (!registry.get('ui-panel')) registry.define('ui-panel', UiPanelElement);
}

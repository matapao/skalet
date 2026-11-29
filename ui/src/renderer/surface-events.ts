// What the person does in a surface, as the window's events (WindowEvent): its buttons' actions, and its blocks' own (a
// sort, a slide, a device's switch), for a host that draws surfaces itself
// (drawSurface, mountView) and passes them to the session (ui.event), as the shell does.
import type { WindowEvent } from '../shell-types.js';
import { BLOCK_ACTION } from './dom.js';

/** A button's action in a view's surface (A2UI's action), as the window reports it. */
export function actionEvent(view: string, action: unknown): WindowEvent {
  const { name, context } = (action ?? {}) as { name?: unknown; context?: unknown };
  return {
    type: 'action',
    view,
    ...(typeof name === 'string' ? { name } : {}),
    ...(context === undefined ? {} : { context }),
  };
}

/** A block's own action in a view (what it sends from where it is drawn), as the window reports it: an operation
 *  wherever it is; an action inside a view only in a view. Undefined for anything else. */
export function blockEvent(view: string | undefined, detail: unknown): WindowEvent | undefined {
  if (!detail || typeof detail !== 'object') return undefined;
  const d = detail as Record<string, unknown>;
  if (d.type === 'operation' && typeof d.name === 'string' && d.name) return d as WindowEvent;
  if (d.type === 'view' && typeof d.action === 'string' && view !== undefined) return { ...d, view } as WindowEvent;
  return undefined;
}

type Route = { view: string; emit: (e: WindowEvent) => void; listener: (e: Event) => void };
const routes = new WeakMap<Element, Route>();

/** An element whose surface's blocks report what the person does in them, as events of the view drawn there now. */
export function routeBlockActions(host: Element, view: string, emit: (e: WindowEvent) => void): void {
  const route = routes.get(host);
  if (route) {
    route.view = view;
    route.emit = emit;
    return;
  }
  const made: Route = {
    view,
    emit,
    listener: (e) => {
      const event = blockEvent(made.view, (e as CustomEvent).detail);
      if (event) made.emit(event);
    },
  };
  host.addEventListener(BLOCK_ACTION, made.listener);
  routes.set(host, made);
}
/** The element's blocks report nothing any more. */
export function stopBlockActions(host: Element): void {
  const route = routes.get(host);
  if (!route) return;
  host.removeEventListener(BLOCK_ACTION, route.listener);
  routes.delete(host);
}

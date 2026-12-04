// For tests only, never bundled: a parent page's window and a sandboxed frame's, in memory, with everything posted
// to either kept, and the environment as each side sees it, for the bridge between them.
import { setEnvironment, type MessageEventLike, type PortLike, type WindowLike } from '../env.ts';

type Listener = (event: MessageEventLike) => void;

/** A parent window and a frame's window, with everything posted to either kept. */
export function windows() {
  const posted: { to: string; data: unknown; target: string }[] = [];
  const listening = { parent: new Set<Listener>(), frame: new Set<Listener>() };
  const dispatch = (to: Set<Listener>, event: MessageEventLike) => queueMicrotask(() => to.forEach((l) => l(event)));
  // The parent as a frame sees it: what it posts there comes from that frame's window, with the sandbox's origin.
  const parentFor = (source: WindowLike): WindowLike => ({
    postMessage(data, target, transfer) {
      posted.push({ to: 'parent', data, target });
      dispatch(listening.parent, { data, origin: 'null', source, ports: (transfer ?? []) as PortLike[] });
    },
  });
  const parent: WindowLike = {
    postMessage() {},
    addEventListener: (_type, l) => listening.parent.add(l),
    removeEventListener: (_type, l) => listening.parent.delete(l),
  };
  const frame: WindowLike & { parent: WindowLike } = {
    parent: { postMessage() {} },
    postMessage(data, target) {
      posted.push({ to: 'frame', data, target });
      dispatch(listening.frame, { data, origin: 'http://app.test', source: frame.parent, ports: [] });
    },
    addEventListener: (_type, l) => listening.frame.add(l),
    removeEventListener: (_type, l) => listening.frame.delete(l),
  };
  frame.parent = parentFor(frame);
  const element = {
    contentWindow: frame as WindowLike,
    src: 'http://frame.test/app/',
    getAttribute: (name: string) => (name === 'sandbox' ? 'allow-scripts' : null),
  };
  return { parent, frame, element, posted, listening, parentFor };
}

/** The environment as the parent page sees it; returns the function that puts the browser's back. */
export const asParent = (w: ReturnType<typeof windows>) => setEnvironment({ window: () => w.parent, location: () => new URL('http://app.test/') });
/** The environment as the frame sees it: its parent is the app's origin. */
export const asFrame = (w: ReturnType<typeof windows>) =>
  setEnvironment({
    window: () => w.frame,
    location: () => ({
      href: 'http://frame.test/app/',
      protocol: 'http:',
      host: 'frame.test',
      ancestorOrigins: { length: 1, 0: 'http://app.test' },
    }),
  });

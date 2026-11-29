// Each sandboxed MCP App has its own display bridge: a mount, one for each document that initializes in the frame. The
// window answers what is the display's own (ui/initialize, ping, ui/request-display-mode, the frame's size) as MCP Apps'
// AppBridge answers it, and carries every other message to the host, which keeps the connector connection and answers
// it (server/apps.ts) through send(). An app hears what changes in its host context (the theme, the window's language,
// its frame's width, the host's style variables), and is asked to tear down (ui/resource-teardown) before its frame
// goes. The frames are the host's own: an iframe it makes for each app, sandboxed without same-origin rights (so its
// documents have an opaque origin), marked data-app-frame (its id) and data-app-resource (its ui:// address). Plain
// JSON-RPC 2.0 (app-rpc.ts): no MCP SDK in the browser.
import { APP_FRAME, APP_RESOURCE, FRAMES_LEAVING } from './frames.js';
import { appRpcOf, isResponseTo, type AppRpc, type RpcId } from '../app-rpc.js';
import {
  contextChanges,
  DISPLAY_METHODS,
  displayAnswer,
  HOST_CONTEXT_CHANGED,
  hostContextOf,
  INITIALIZE,
  initializeParams,
  LOCAL_REQUESTS,
  localeOf,
  protocolFor,
  TEARDOWN,
  type HostContext,
} from '../app-display.js';

/** How long an app has to answer its teardown before its frame goes anyway, in milliseconds. */
const TEARDOWN_WAIT = 500;
/** To an app's frame. Its document's origin is opaque ('null') and cannot be named as a target, so the target is "*":
 *  the message goes to this frame's own Window and nowhere else, and its contents are not logged. */
const postToApp = (frame: HTMLIFrameElement, message: unknown) => {
  // nosemgrep: javascript.browser.security.wildcard-postmessage-configuration.wildcard-postmessage-configuration -- an app frame's origin is opaque ('null'), which cannot be named; the message goes to this frame's own window only
  frame.contentWindow?.postMessage(message, '*');
};

/** One message of an app's for the host: the frame it came from (its data-app-frame), its ui:// resource, the mount of
 *  the document that sent it (a frame's next document has another), and the message. */
export type AppFrameMessage = { frame: string; resource: string; mount: string; msg: AppRpc };
export type AppFramesOptions = {
  /** The window's language, a BCP 47 tag ('nb-NO'); without one, the browser's. */
  locale?: string;
  /** The host's style variables an app may take up (MCP Apps' host context styles.variables). */
  styles?: Record<string, string>;
};

/** The app frames in root, as their MCP Apps bridge. The theme is root's data-theme ('light' or 'dark'), else the
 *  system's. */
export function connectAppFrames(
  root: HTMLElement,
  emit: (message: AppFrameMessage) => void,
  options: AppFramesOptions = {},
) {
  const mounts = new Map<HTMLIFrameElement, ReturnType<typeof mountOf>>();
  const view = root.ownerDocument.defaultView;
  // What can change while an app runs: the theme (the shell's own, else the system's) and the language (the host's,
  // else the browser's). Its frame's width is the frame's own.
  const darkScheme = view?.matchMedia('(prefers-color-scheme: dark)');
  let locale = localeOf(options.locale),
    styles = { ...options.styles },
    teardowns = 0;
  const themeNow = (): HostContext['theme'] => {
    const dark = root.dataset.theme ? root.dataset.theme === 'dark' : !!darkScheme?.matches;
    return dark ? 'dark' : 'light';
  };
  const localeNow = () => locale ?? localeOf(view?.navigator.language);
  const now = (frame: HTMLIFrameElement) => ({ theme: themeNow(), locale: localeNow(), width: frame.clientWidth });
  // A mount is the document's that initialized it. Each document in a frame ends its loading with a load event: how many
  // a frame has had, and the last that was a mounted document's own. A document that asks before it loads has its load
  // next; one that loads first has had it. A later load is another document's (a link the person followed, a reload),
  // which starts with no mount and initializes for one of its own. Its load is all the frame says of a new document:
  // what it sends before then still goes as the last one's. One order reads the same both ways, a document that
  // initializes again after its load and then leaves: its mount stays with the next, until that one initializes or loads.
  const seen = new WeakMap<HTMLIFrameElement, { loads: number; claimed: number }>();
  const seenOf = (frame: HTMLIFrameElement) => {
    let frameSeen = seen.get(frame);
    if (!frameSeen) seen.set(frame, (frameSeen = { loads: 0, claimed: 0 }));
    return frameSeen;
  };
  const onLoad = (event: Event) => {
    const frame = event.target as HTMLIFrameElement;
    if (frame.localName !== 'iframe' || !frame.hasAttribute(APP_FRAME)) return;
    const frameSeen = seenOf(frame),
      current = mounts.get(frame);
    frameSeen.loads++;
    if (current && frameSeen.loads === current.ownLoad) frameSeen.claimed = frameSeen.loads;
    else current?.close();
  };
  root.addEventListener('load', onLoad, true);

  function mountOf(frame: HTMLIFrameElement, requestedVersion: string) {
    const token = Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) =>
      byte.toString(16).padStart(2, '0'),
    ).join('');
    const frameSeen = seenOf(frame),
      loadedFirst = frameSeen.loads > frameSeen.claimed;
    const ownLoad = loadedFirst ? frameSeen.loads : frameSeen.loads + 1;
    if (loadedFirst) frameSeen.claimed = ownLoad;
    // What the app was told last: at initialize, then as it changes.
    const hostContext: HostContext = hostContextOf(
      now(frame),
      styles,
      Intl.DateTimeFormat().resolvedOptions().timeZone,
    );
    // Retain compatibility with deployed apps using the older inline display protocol.
    const protocolVersion = protocolFor(requestedVersion);
    const active = () => root.contains(frame) && mounts.get(frame)?.token === token;
    const post = (message: unknown) => {
      if (active()) postToApp(frame, message);
    };
    const reply = (id: RpcId, result: unknown) => post({ jsonrpc: '2.0', id, result });
    const fail = (id: RpcId, code: number, message: string) => post({ jsonrpc: '2.0', id, error: { code, message } });
    // Its teardown: asked once, and over when it answers or its wait is.
    let tearingDown: Promise<void> | undefined, awaited: { id: string; over: () => void } | undefined;
    const mount = {
      token,
      ownLoad,
      post,
      close() {
        if (mounts.get(frame) !== mount) return;
        mounts.delete(frame);
        widths.unobserve(frame);
      },
      /** A display method: answered as AppBridge answers it. */
      receive(rpc: AppRpc) {
        const answer = displayAnswer(rpc, hostContext, protocolVersion);
        if (!answer) return;
        if ('height' in answer) {
          if (active()) frame.style.height = `${answer.height}px`;
        } else if (rpc.id !== undefined) {
          if ('result' in answer) reply(rpc.id, answer.result);
          else fail(rpc.id, answer.error.code, answer.error.message);
        }
      },
      setStyles: (variables: Record<string, string>) =>
        post({ jsonrpc: '2.0', method: HOST_CONTEXT_CHANGED, params: { styles: { variables } } }),
      /** What has changed in its host context since it was told: those fields alone, in one notification. A frame out of
       *  sight has no width to tell; it tells its width again once it is back. */
      retell() {
        const changed = contextChanges(hostContext, now(frame));
        if (!changed) return;
        Object.assign(hostContext, changed);
        post({ jsonrpc: '2.0', method: HOST_CONTEXT_CHANGED, params: changed });
      },
      /** Asks it to tear down: over once it answers, or once the wait is over; undefined when its frame has gone already. */
      tearDown(): Promise<void> | undefined {
        if (!active()) return undefined;
        tearingDown ??= new Promise<void>((resolve) => {
          const timer = setTimeout(over, TEARDOWN_WAIT);
          function over() {
            clearTimeout(timer);
            awaited = undefined;
            resolve();
          }
          awaited = { id: `ui-teardown-${++teardowns}`, over };
          post({ jsonrpc: '2.0', id: awaited.id, method: TEARDOWN, params: {} });
        });
        return tearingDown;
      },
      /** Whether data is its answer to the teardown it was asked: its wait is then over. */
      answered(data: unknown) {
        if (!awaited || !isResponseTo(data, awaited.id)) return false;
        awaited.over();
        return true;
      },
    };
    widths.observe(frame);
    return mount;
  }

  const retellAll = () => {
    for (const current of mounts.values()) current.retell();
  };
  darkScheme?.addEventListener('change', retellAll); // the system's theme, which the shell follows unless it has its own
  // An app frame's width, told once an animation frame at most. Its height is the app's own (size-changed): a change of
  // height alone tells the app nothing, as it is what the app asked for.
  const resized = new Set<HTMLIFrameElement>();
  let retelling = 0;
  const widths = new ResizeObserver((entries) => {
    for (const entry of entries) resized.add(entry.target as HTMLIFrameElement);
    if (retelling) return;
    retelling = (view ?? window).requestAnimationFrame(() => {
      retelling = 0;
      for (const frame of resized) mounts.get(frame)?.retell();
      resized.clear();
    });
  });

  /** The teardowns of the initialized apps in within, asked now. */
  const tearDownIn = (within: Element) => {
    const waits: Promise<void>[] = [];
    for (const [frame, current] of mounts) {
      const wait = within.contains(frame) ? current.tearDown() : undefined;
      if (wait) waits.push(wait);
    }
    return waits;
  };
  // frames drawn over in place: they go at once, so their apps are asked and not waited for
  const onLeaving = (event: Event) => void tearDownIn(event.target as Element);
  root.addEventListener(FRAMES_LEAVING, onLeaving);

  const removals = new MutationObserver((records) => {
    if (!mounts.size || !records.some((record) => record.removedNodes.length)) return;
    for (const [frame, connection] of mounts) if (!root.contains(frame)) connection.close();
  });

  return {
    receive(event: MessageEvent) {
      // An app's frame has no same-origin rights, so its documents have an opaque origin; a message from any other is not an app's.
      if (event.origin !== 'null' || event.data?.jsonrpc !== '2.0') return;
      const frame = [...root.querySelectorAll<HTMLIFrameElement>(`iframe[${APP_FRAME}]`)].find(
        (candidate) => candidate.contentWindow === event.source,
      );
      const resource = frame?.getAttribute(APP_RESOURCE);
      if (!frame || !resource) return;
      if (mounts.get(frame)?.answered(event.data)) return; // its answer to the window's own request, which is the window's alone
      const rpc = appRpcOf(event.data);
      if (!rpc) return;
      if (rpc.method === INITIALIZE && rpc.id !== undefined) {
        // Early embedded views may omit appInfo or capabilities when asking only for host context.
        const params = initializeParams(rpc.params);
        if (!params) {
          postToApp(frame, {
            jsonrpc: '2.0',
            id: rpc.id,
            error: { code: -32602, message: 'Invalid app initialization parameters' },
          });
          return;
        }
        rpc.params = params;
        mounts.get(frame)?.close();
        mounts.set(frame, mountOf(frame, params.protocolVersion));
        removals.observe(root, { childList: true, subtree: true }); // a frame taken out of the window takes its mount along
      }
      const current = mounts.get(frame);
      if (!current) return;
      if (DISPLAY_METHODS.has(rpc.method)) current.receive(rpc);
      if (LOCAL_REQUESTS.has(rpc.method)) return;
      emit({ frame: frame.getAttribute(APP_FRAME) ?? '', resource, mount: current.token, msg: rpc });
    },
    /** The host's style variables changed: each app hears them. */
    setStyles(variables: Record<string, string>) {
      styles = { ...variables };
      for (const current of mounts.values()) current.setStyles(styles);
    },
    /** The shell's theme changed: each app hears its new one. */
    themeChanged: retellAll,
    /** The window's language, a BCP 47 tag; none, or one that is not a tag: the browser's. Each app hears it. */
    setLocale(tag?: string) {
      locale = localeOf(tag);
      retellAll();
    },
    /** Asks each app in within whose document has initialized to tear down: over once each has answered or its wait is
     *  over; undefined when there is none. */
    tearDown(within: Element): Promise<unknown> | undefined {
      const waits = tearDownIn(within);
      return waits.length ? Promise.all(waits) : undefined;
    },
    /** The host's answer, or its notification, to the document of that mount in that frame; nothing when that document
     *  has gone (a frame's next document has a mount of its own). */
    send(frameId: string, mount: string, message: unknown) {
      if (!message || typeof message !== 'object') return;
      for (const [frame, current] of mounts) {
        if (current.token === mount && frame.getAttribute(APP_FRAME) === frameId) {
          current.post(message);
          return;
        }
      }
    },
    destroy() {
      removals.disconnect();
      widths.disconnect();
      (view ?? window).cancelAnimationFrame(retelling);
      retelling = 0;
      darkScheme?.removeEventListener('change', retellAll);
      root.removeEventListener('load', onLoad, true);
      root.removeEventListener(FRAMES_LEAVING, onLeaving);
      for (const current of mounts.values()) current.close();
    },
  };
}

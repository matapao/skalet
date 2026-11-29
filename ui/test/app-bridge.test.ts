// The display bridge's own rules, in Node, with stand-ins for the few parts of a window it touches (its frames, their
// windows, the observers, an animation frame): a mount for each document that initializes in a frame, told apart by
// the frame's loads; messages only from an app's frame, with its opaque origin; the host's answers to that document
// alone; its host context retold once an animation frame; its teardown answered or waited out; and nothing more once
// its frame or the bridge is gone. The same bridge runs in Chromium in app-frames.test.ts.
import { afterEach, beforeEach, test, vi } from 'vitest';
import assert from 'node:assert/strict';
import { connectAppFrames, type AppFrameMessage } from '../src/renderer/mcp-app-bridge.js';
import { framesLeaving, FRAMES_LEAVING } from '../src/renderer/frames.js';

type Listener = (event: { target?: unknown; matches?: boolean }) => void;
type Posted = { message: unknown; target: string };
/** An app's frame: its attributes, its window (what was posted to it), its width and its height. */
function frameOf(id: string, resource: string | null = `ui://test/${id}`) {
  const attributes = new Map<string, string>([['data-app-frame', id]]);
  if (resource) attributes.set('data-app-resource', resource);
  const posted: Posted[] = [];
  return {
    localName: 'iframe',
    clientWidth: 600,
    style: { height: '' },
    posted,
    contentWindow: { postMessage: (message: unknown, target: string) => posted.push({ message, target }) },
    getAttribute: (name: string) => attributes.get(name) ?? null,
    hasAttribute: (name: string) => attributes.has(name),
  };
}
type Frame = ReturnType<typeof frameOf>;

let resizes: ((entries: { target: unknown }[]) => void)[] = [];
let mutations: ((records: { removedNodes: unknown[] }[]) => void)[] = [];
let observed: Set<unknown>;
beforeEach(() => {
  resizes = [];
  mutations = [];
  observed = new Set();
  vi.stubGlobal(
    'ResizeObserver',
    class {
      constructor(callback: (entries: { target: unknown }[]) => void) {
        resizes.push(callback);
      }
      observe = (target: unknown) => observed.add(target);
      unobserve = (target: unknown) => observed.delete(target);
      disconnect = () => observed.clear();
    },
  );
  vi.stubGlobal(
    'MutationObserver',
    class {
      constructor(callback: (records: { removedNodes: unknown[] }[]) => void) {
        mutations.push(callback);
      }
      observe() {}
      disconnect() {}
    },
  );
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

/** A window with frames in its root: the system's theme, its language, and its animation frames, run when asked. */
function windowWith(frames: Frame[], o: { dark?: boolean; language?: string } = {}) {
  const listeners = new Map<string, Listener[]>();
  const scheme: Listener[] = [];
  const animations: (() => void)[] = [];
  const view = {
    matchMedia: () => ({
      matches: !!o.dark,
      addEventListener: (_: string, l: Listener) => scheme.push(l),
      removeEventListener: (_: string, l: Listener) => scheme.splice(scheme.indexOf(l), 1),
    }),
    navigator: { language: o.language ?? 'de-DE' },
    requestAnimationFrame: (run: () => void) => animations.push(run),
    cancelAnimationFrame: () => {},
  };
  const inside = new Set<unknown>(frames);
  const root = {
    dataset: {} as Record<string, string>,
    ownerDocument: { defaultView: view },
    contains: (node: unknown) => inside.has(node),
    querySelectorAll: () => [...inside].filter((f) => (f as Frame).localName === 'iframe'),
    addEventListener: (type: string, l: Listener) => listeners.set(type, [...(listeners.get(type) ?? []), l]),
    removeEventListener: (type: string, l: Listener) =>
      listeners.set(
        type,
        (listeners.get(type) ?? []).filter((x) => x !== l),
      ),
  };
  const asked: AppFrameMessage[] = [];
  const bridge = connectAppFrames(root as unknown as HTMLElement, (m) => asked.push(m), { styles: { '--x': '1' } });
  return {
    root,
    asked,
    bridge,
    fire: (type: string, target: unknown) => {
      for (const l of listeners.get(type) ?? []) l({ target });
    },
    listening: (type: string) => (listeners.get(type) ?? []).length,
    systemTheme: (dark: boolean) => {
      for (const l of scheme) l({ matches: dark });
    },
    schemeListeners: () => scheme.length,
    animate: () => animations.splice(0).forEach((run) => run()),
    remove: (frame: Frame) => {
      inside.delete(frame);
      for (const m of mutations) m([{ removedNodes: [frame] }]);
    },
    /** A message from a frame's window, as the browser delivers it. */
    from: (frame: Frame, data: unknown, origin = 'null') =>
      bridge.receive({ origin, data, source: frame.contentWindow } as unknown as MessageEvent),
  };
}
const init = (id: number | string = 1, protocolVersion = '2026-01-26') => ({
  jsonrpc: '2.0',
  id,
  method: 'ui/initialize',
  params: { protocolVersion, appInfo: { name: 'a', version: '1' }, appCapabilities: {} },
});
const last = (frame: Frame) => frame.posted.at(-1)?.message as Record<string, unknown> | undefined;

test('an app that initializes is answered by the display, in its protocol; its other messages go to the host with its mount', () => {
  const a = frameOf('a');
  const w = windowWith([a], { language: 'nb-no' });
  w.from(a, init(1));
  const answer = last(a) as { id: number; result: { protocolVersion: string; hostContext: Record<string, unknown> } };
  assert.equal(a.posted[0]?.target, '*', "to the frame's own window: its origin is opaque, and cannot be named");
  assert.equal(answer.id, 1);
  assert.equal(answer.result.protocolVersion, '2026-01-26');
  assert.equal(answer.result.hostContext.locale, 'nb-NO');
  assert.equal(answer.result.hostContext.theme, 'light');
  assert.deepEqual(answer.result.hostContext.styles, { variables: { '--x': '1' } });
  w.from(a, { jsonrpc: '2.0', id: 2, method: 'ping' });
  assert.deepEqual(last(a), { jsonrpc: '2.0', id: 2, result: {} });
  w.from(a, { jsonrpc: '2.0', id: 3, method: 'ui/request-display-mode', params: { mode: 'pip' } });
  assert.deepEqual(last(a), { jsonrpc: '2.0', id: 3, result: { mode: 'inline' } });
  w.from(a, { jsonrpc: '2.0', id: 4, method: 'ui/request-display-mode', params: { mode: 'huge' } });
  assert.equal((last(a)?.error as { code: number } | undefined)?.code, -32602);
  w.from(a, { jsonrpc: '2.0', method: 'ui/notifications/size-changed', params: { height: 300 } });
  assert.equal(a.style.height, '300px');
  w.from(a, { jsonrpc: '2.0', id: 5, method: 'tools/call', params: { name: 'x' } });
  assert.deepEqual(
    w.asked.map((m) => [m.frame, m.resource, m.msg.method]),
    [
      ['a', 'ui://test/a', 'ui/initialize'],
      ['a', 'ui://test/a', 'ui/notifications/size-changed'],
      ['a', 'ui://test/a', 'tools/call'],
    ],
  );
  const mount = w.asked[2]?.mount ?? '';
  assert.match(mount, /^[0-9a-f]{32}$/);
  w.bridge.send('a', 'another', { jsonrpc: '2.0', id: 5, result: { wrong: true } });
  w.bridge.send('b', mount, { jsonrpc: '2.0', id: 5, result: { wrong: true } });
  w.bridge.send('a', mount, 'not an object');
  w.bridge.send('a', mount, { jsonrpc: '2.0', id: 5, result: { content: [] } });
  assert.deepEqual(last(a), { jsonrpc: '2.0', id: 5, result: { content: [] } });
  // an older app is answered in its protocol; a bad initialization is refused, and keeps the mount it had
  w.from(a, init(6, '2025-11-21'));
  assert.equal((last(a)?.result as { protocolVersion: string } | undefined)?.protocolVersion, '2025-11-21');
  w.from(a, { jsonrpc: '2.0', id: 7, method: 'ui/initialize', params: { protocolVersion: 7 } });
  assert.deepEqual(last(a), {
    jsonrpc: '2.0',
    id: 7,
    error: { code: -32602, message: 'Invalid app initialization parameters' },
  });
});

test('only an app frame, with its opaque origin and JSON-RPC, is heard; nothing before it initializes reaches the host', () => {
  const a = frameOf('a');
  const bare = frameOf('bare', null);
  const w = windowWith([a, bare]);
  w.from(a, init(), 'https://elsewhere.example');
  w.from(a, { hello: true });
  w.from(bare, init());
  w.bridge.receive({ origin: 'null', data: init(), source: {} } as unknown as MessageEvent);
  w.from(a, { jsonrpc: '2.0', method: 7 });
  w.from(a, { jsonrpc: '2.0', id: 1, method: 'tools/call' }); // before it initialized
  assert.equal(a.posted.length + bare.posted.length, 0);
  assert.equal(w.asked.length, 0);
});

test("a frame's next document starts with no mount: its load ends the last one's, which then hears nothing", () => {
  const a = frameOf('a');
  const w = windowWith([a]);
  w.from(a, init(1)); // asked before its load
  w.fire('load', a); // its own load
  const first = w.asked[0]?.mount ?? '';
  w.from(a, { jsonrpc: '2.0', id: 2, method: 'tools/call' });
  assert.equal(w.asked.length, 2, 'still its own document');
  w.fire('load', a); // another document (a reload)
  w.from(a, { jsonrpc: '2.0', id: 3, method: 'tools/call' });
  assert.equal(w.asked.length, 2, 'the next document has no mount until it initializes');
  w.bridge.send('a', first, { jsonrpc: '2.0', id: 2, result: {} });
  assert.equal(a.posted.length, 1, "the last document's answer goes nowhere");
  w.fire('load', a); // a document that loads first, then initializes
  w.from(a, init(4));
  w.fire('load', { localName: 'div', hasAttribute: () => false });
  w.fire('load', frameOf('unknown'));
  w.from(a, { jsonrpc: '2.0', id: 5, method: 'tools/call' });
  assert.notEqual(w.asked.at(-1)?.mount, first);
  assert.equal(w.asked.at(-1)?.msg.id, 5);
});

test('an app hears what changed of its host context, once an animation frame for its width; a frame out of sight tells none', () => {
  const a = frameOf('a');
  const w = windowWith([a]);
  w.from(a, init());
  const told = () =>
    a.posted
      .map((p) => p.message as Record<string, unknown>)
      .filter((m) => m.method === 'ui/notifications/host-context-changed');
  w.bridge.setLocale('en-gb');
  assert.deepEqual(told().at(-1)?.params, { locale: 'en-GB' });
  w.bridge.setLocale('not a tag!'); // the browser's again
  assert.deepEqual(told().at(-1)?.params, { locale: 'de-DE' });
  w.root.dataset.theme = 'dark';
  w.bridge.themeChanged();
  assert.deepEqual(told().at(-1)?.params, { theme: 'dark' });
  delete w.root.dataset.theme;
  w.systemTheme(false);
  assert.deepEqual(told().at(-1)?.params, { theme: 'light' });
  const before = told().length;
  w.bridge.themeChanged();
  assert.equal(told().length, before, 'nothing changed, nothing told');
  a.clientWidth = 420;
  for (const r of resizes) r([{ target: a }]);
  for (const r of resizes) r([{ target: a }]); // a second resize in the same frame waits for it
  assert.equal(told().length, before);
  w.animate();
  assert.deepEqual(told().at(-1)?.params, { containerDimensions: { width: 420, maxHeight: 2000 } });
  a.clientWidth = 0;
  for (const r of resizes) r([{ target: a }]);
  w.animate();
  assert.equal(told().length, before + 1, 'a frame out of sight tells no width');
  w.bridge.setStyles({ '--y': '2' });
  assert.deepEqual(told().at(-1)?.params, { styles: { variables: { '--y': '2' } } });
});

test('apps are asked to tear down: an answer ends the wait, silence waits it out; a frame that goes is asked as it goes', async () => {
  vi.useFakeTimers();
  const a = frameOf('a');
  const b = frameOf('b');
  const w = windowWith([a, b]);
  w.from(a, init());
  w.from(b, init());
  const holder = { contains: (node: unknown) => node === a || node === b };
  const waiting = w.bridge.tearDown(holder as unknown as Element);
  assert.ok(waiting);
  const asked = (f: Frame) =>
    f.posted.map((p) => p.message as Record<string, unknown>).find((m) => m.method === 'ui/resource-teardown');
  const askedA = asked(a)!;
  assert.ok(asked(b));
  w.from(a, { jsonrpc: '2.0', id: askedA.id, result: {} }); // a answers
  assert.equal(
    w.asked.filter((m) => m.msg.method === 'ui/resource-teardown').length,
    0,
    "its answer is the window's alone",
  );
  await vi.advanceTimersByTimeAsync(500); // b is waited out
  await waiting;
  assert.equal(w.bridge.tearDown({ contains: () => false } as unknown as Element), undefined, 'no app there');
  // asked once: a second ask is the same wait
  const c = frameOf('c');
  const w2 = windowWith([c]);
  w2.from(c, init());
  w2.fire(FRAMES_LEAVING, { contains: (node: unknown) => node === c });
  assert.ok(asked(c));
  const count = c.posted.length;
  w2.fire(FRAMES_LEAVING, { contains: (node: unknown) => node === c });
  assert.equal(c.posted.length, count);
  await vi.advanceTimersByTimeAsync(500);
});

test('a frame taken out of the window takes its mount along; the bridge destroyed hears nothing more', () => {
  const a = frameOf('a');
  const b = frameOf('b');
  const w = windowWith([a, b]);
  w.from(a, init());
  w.from(b, init());
  const mountB = w.asked[1]?.mount ?? '';
  for (const m of mutations) m([{ removedNodes: [] }]); // nothing removed: nothing closes
  w.remove(a);
  assert.equal(observed.has(a), false, 'its width is no longer watched');
  assert.equal(w.bridge.tearDown({ contains: (n: unknown) => n === a } as unknown as Element), undefined);
  assert.equal(w.listening('load'), 1);
  w.bridge.destroy();
  assert.equal(w.listening('load'), 0);
  assert.equal(w.listening(FRAMES_LEAVING), 0);
  assert.equal(w.schemeListeners(), 0);
  const posted = b.posted.length;
  w.bridge.send('b', mountB, { jsonrpc: '2.0', method: 'x' });
  assert.equal(b.posted.length, posted);
});

test('frames that go with what holds them are told of only where there is an app frame', () => {
  const sent: string[] = [];
  const holder = (has: boolean) => ({
    querySelector: () => (has ? {} : null),
    dispatchEvent: (e: Event) => sent.push(`${e.type} ${String(e.bubbles)}`),
  });
  framesLeaving(holder(false) as unknown as Element);
  framesLeaving(holder(true) as unknown as Element);
  assert.deepEqual(sent, [`${FRAMES_LEAVING} true`]);
});

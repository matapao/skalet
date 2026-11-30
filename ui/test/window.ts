// A host's window in Chromium for the browser tests: the fixtures' page (fixtures/app.ts) from one loopback origin, and
// the MCP Apps it frames from another (frames.localhost), each app's page given by the test. All synthetic.
import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import type { Browser, Frame, Page } from 'playwright';
import { listenLoopback } from '../src/server/loopback.js';
import { chromium } from './helpers.js';

const PAGE = `<!doctype html><html><head><meta charset="utf-8"><title>host</title></head>
<body><div id="surfaces" style="width: 600px"></div><div id="apps" style="width: 640px"></div>
<script type="module" src="/app.bundle.js"></script></body></html>`;

/** An MCP App's page: it keeps what the window posts it (said), and can ask (call), tell, and initialize (init).
 *  answerTeardown: whether it answers ui/resource-teardown, in ms; without it, it answers another id instead. */
export const appPage = (answerTeardown?: number) => `<!doctype html><p>app</p><script>
const said = []; let n = 0; const waiting = new Map(); window.said = said;
addEventListener('message', e => {
  if (e.source !== parent) return;
  said.push(e.data); waiting.get(e.data?.id)?.(e.data);
  if (e.data?.method !== 'ui/resource-teardown') return;
  const id = ${answerTeardown === undefined ? "e.data.id + '-other'" : 'e.data.id'};
  setTimeout(() => parent.postMessage({ jsonrpc: '2.0', id, result: {} }, '*'), ${answerTeardown ?? 0});
});
window.call = (method, params) => new Promise(done => { const id = ++n; waiting.set(id, done); parent.postMessage({ jsonrpc: '2.0', id, method, ...(params ? { params } : {}) }, '*'); });
window.tell = (method, params) => parent.postMessage({ jsonrpc: '2.0', method, params }, '*');
window.init = (protocolVersion = '2026-01-26') => call('ui/initialize', { protocolVersion, appInfo: { name: 'test', version: '1' }, appCapabilities: {} });
</script>`;

export type TestWindow = {
  browser: Browser;
  /** The frames' origin, where the apps' pages are served. */
  framesAt: string;
  /** A new page of the host's window, its fixture loaded. */
  open(options?: { colorScheme?: 'light' | 'dark'; locale?: string }): Promise<Page>;
  /** The app frame of that data-app-frame, once its document has loaded. */
  appIn(page: Page, frame: string): Promise<Frame>;
  close(): Promise<void>;
};

/** Start the two origins and Chromium; files: each app page by its path on the frames' origin. */
export async function testWindow(files: Record<string, string>): Promise<TestWindow> {
  const bundle = fs.readFileSync(path.join(import.meta.dirname, 'fixtures', 'app.bundle.js'));
  const site = http.createServer((req, res) => {
    if (req.url === '/app.bundle.js') res.writeHead(200, { 'Content-Type': 'text/javascript' }).end(bundle);
    else res.writeHead(200, { 'Content-Type': 'text/html' }).end(PAGE);
  });
  const frames = http.createServer((req, res) => {
    const at = new URL(req.url ?? '/', 'http://x').pathname;
    res.writeHead(files[at] ? 200 : 404, { 'Content-Type': 'text/html' }).end(files[at] ?? '');
  });
  // a server that can't bind rejects the start, its error said, and neither is left open
  const bound = await Promise.allSettled([site, frames].map(listenLoopback));
  const refused = bound.find((b) => b.status === 'rejected');
  if (refused) {
    for (const s of [site, frames]) if (s.listening) s.close();
    throw refused.reason;
  }
  const port = (s: http.Server) => (s.address() as { port: number }).port;
  const browser = await chromium.launch();
  return {
    browser,
    framesAt: `http://frames.localhost:${port(frames)}`,
    async open(options = {}) {
      const page = await browser.newPage({
        viewport: { width: 1000, height: 800 },
        colorScheme: options.colorScheme ?? 'light',
        locale: options.locale ?? 'de-DE',
      });
      await page.goto(`http://127.0.0.1:${port(site)}/`);
      await page.waitForFunction(() => window.app !== undefined);
      return page;
    },
    async appIn(page, frame) {
      const element = await page.waitForSelector(`iframe[data-app-frame="${frame}"]`);
      const content = await element.contentFrame();
      if (!content) throw new Error(`no frame ${frame}`);
      await content.waitForFunction(() => typeof window.init === 'function');
      return content;
    },
    async close() {
      await browser.close();
      site.close();
      frames.close();
    },
  };
}

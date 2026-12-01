// What an app says of itself (status.ts), heard by a stand-in for Skalet's local socket: the hello with the app's own
// token, then app.status, counts as Skalet takes them; the connection opened again while something is still reported;
// and nothing at all where the app runs on its own.
import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import { mkdtempSync, rmSync } from 'node:fs';
import { createServer, type Server, type Socket } from 'node:net';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { test } from 'node:test';
import { setTimeout as delay } from 'node:timers/promises';
import { skaletApp, StatusReporter } from '../src/index.ts';

/** How long a test waits for a line, or a connection, before it fails: a limit on a wait, never a pause. */
const WAIT_MS = 3000;

type Line = { method?: string; params?: Record<string, unknown> };

/** A stand-in for Skalet's local socket: every connection, and every line on it, as they come. */
async function skalet(t: test.TestContext, address: 'unix' | 'tcp') {
  const connections: Socket[] = [];
  const lines: Line[] = [];
  const waiting: (() => void)[] = [];
  const told = () => waiting.splice(0).forEach((wake) => wake());
  const server: Server = createServer((socket) => {
    connections.push(socket);
    let buffered = '';
    socket.setEncoding('utf8');
    socket.on('data', (chunk: string) => {
      buffered += chunk;
      let at: number;
      while ((at = buffered.indexOf('\n')) >= 0) {
        lines.push(JSON.parse(buffered.slice(0, at)) as Line);
        buffered = buffered.slice(at + 1);
      }
      told();
    });
    told();
  });
  const folder = mkdtempSync(path.join(tmpdir(), 'skalet-status-'));
  t.after(() => {
    for (const socket of connections) socket.destroy();
    server.close();
    rmSync(folder, { recursive: true, force: true });
  });
  const socketPath = path.join(folder, 'spaces.sock');
  await new Promise<void>((resolve) => {
    if (address === 'unix') server.listen(socketPath, resolve);
    else server.listen(0, '127.0.0.1', resolve);
  });
  const port = (server.address() as { port?: number }).port;
  /** Waits, within WAIT_MS, until what is wanted is there. */
  const until = async (what: string, ready: () => boolean) => {
    const end = Date.now() + WAIT_MS;
    while (!ready()) {
      if (Date.now() > end) assert.fail(`no ${what} came: ${JSON.stringify(lines)}`);
      await Promise.race([new Promise<void>((wake) => waiting.push(wake)), delay(WAIT_MS, undefined, { ref: false })]);
    }
  };
  return {
    address: address === 'unix' ? `unix:${socketPath}` : `tcp:127.0.0.1:${String(port)}`,
    connections,
    lines,
    until,
  };
}

test('the app says hello with its own token, then how it is, with counts as Skalet takes them', async (t) => {
  const socket = await skalet(t, 'unix');
  const reporter = new StatusReporter({ address: socket.address, token: 'the-apps-token' });
  t.after(() => reporter.close());
  reporter.report({ busy: 2, needs: 1 });
  await socket.until('status', () => socket.lines.length >= 2);
  assert.deepEqual(socket.lines[0], {
    jsonrpc: '2.0',
    id: 1,
    method: 'app.hello',
    params: { token: 'the-apps-token', protocol: 1 },
  });
  assert.deepEqual(socket.lines[1], { jsonrpc: '2.0', method: 'app.status', params: { busy: 2, needs: 1 } });
  reporter.report({ busy: -3, needs: 5000.7 });
  reporter.report({});
  await socket.until('more statuses', () => socket.lines.length >= 4);
  assert.deepEqual(
    socket.lines.slice(2).map((line) => line.params),
    [
      { busy: 0, needs: 1000 },
      { busy: 0, needs: 0 },
    ],
  );
  assert.equal(socket.connections.length, 1, 'one connection for every report');
});

test('a connection that ends is opened again while the app still reports something, and says it again', async (t) => {
  const socket = await skalet(t, 'tcp');
  const reporter = new StatusReporter({ address: socket.address, token: 'tok' }, { againMs: 10 });
  t.after(() => reporter.close());
  reporter.report({ needs: 1 });
  await socket.until('the first status', () => socket.lines.length >= 2);
  socket.connections[0]?.destroy(); // Skalet restarting, say
  await socket.until('a second connection and its status', () => socket.lines.length >= 4);
  assert.equal(socket.connections.length, 2);
  assert.equal(socket.lines[2]?.method, 'app.hello');
  assert.deepEqual(socket.lines[3]?.params, { busy: 0, needs: 1 });
});

/** A connection that only keeps what is written to it, ended when the test says: in place of a socket. */
class StandIn extends EventEmitter {
  written: string[] = [];
  write(text: string) {
    this.written.push(text);
    return true;
  }
  unref() {
    return this;
  }
  setEncoding() {
    return this;
  }
  destroy() {
    this.emit('close');
    return this;
  }
}

test('an app with nothing left to say is not connected again, and a closed reporter reports no more', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  const opened: StandIn[] = [];
  const connect = () => {
    const made = new StandIn();
    opened.push(made);
    return made as unknown as Socket;
  };
  const reporter = new StatusReporter({ address: 'unix:/nowhere', token: 'tok' }, { connect, againMs: 10 });
  reporter.report({ busy: 1 });
  opened[0]?.emit('close'); // ended while it still says it works: opened again after againMs
  t.mock.timers.tick(10);
  assert.equal(opened.length, 2);
  reporter.report({ busy: 0 });
  opened[1]?.emit('close'); // ended with nothing left to say: Skalet took it back already
  t.mock.timers.tick(60_000);
  assert.equal(opened.length, 2);
  reporter.report({ busy: 3 }); // a report after that opens one again
  assert.equal(opened.length, 3);
  reporter.close();
  reporter.report({ busy: 5 });
  t.mock.timers.tick(60_000);
  assert.equal(opened.length, 3, 'a closed reporter connects no more');
  assert.match(opened[2]?.written.join('') ?? '', /"app.status","params":\{"busy":3,"needs":0\}/);
});

test('an app on its own reports to no one, and an app in Skalet reports over the socket Skalet gave it', async (t) => {
  const own = skaletApp(
    {},
    {
      id: 'notes',
      version: '1.0.0',
      data: '/tmp/notes',
      private: '/tmp/notes-private',
      listeners: { main: { host: '127.0.0.1', port: 4400, url: 'http://127.0.0.1:4400' } },
    },
  );
  own.status({ busy: 1 }); // nothing to say it to, and nothing breaks
  const socket = await skalet(t, 'unix');
  const app = skaletApp({
    SKALET_VERSION: '0.1.0',
    SKALET_APP_ID: 'notes',
    SKALET_APP_VERSION: '1.0.0',
    SKALET_APP_DIR: '/d',
    SKALET_APP_DATA: '/data',
    SKALET_APP_PRIVATE: '/private',
    SKALET_PROXY_TOKEN: 'proxy',
    SKALET_SPACES: socket.address,
    SKALET_SPACES_TOKEN: 'its-token',
  });
  app.status({ needs: 2 });
  await socket.until('its status', () => socket.lines.length >= 2);
  assert.deepEqual(socket.lines[0]?.params, { token: 'its-token', protocol: 1 });
  assert.deepEqual(socket.lines[1]?.params, { busy: 0, needs: 2 });
  socket.connections[0]?.destroy();
});

// spaces.bridge(): a parent page shares its space with a sandboxed frame over a MessageChannel. The frame gets the same
// API (state, acts, messages, the binary lane, resync, time, leave) and never a credential; the parent takes the
// handshake only from that frame's window; a frame that asks before the parent listens gets in when it says ready.
import assert from 'node:assert/strict';
import { test, type TestContext } from 'node:test';
import { setEnvironment, type WindowLike } from './env.ts';
import { spaces, type Space } from './index.ts';
import { SpacesServer } from './testing/server.ts';
import { newest, texts, until, wait } from './testing/util.ts';
import { asFrame, asParent, windows } from './testing/windows.ts';

/** Every message any MessagePort carries during the test. */
function portTraffic(t: TestContext): unknown[] {
  const traffic: unknown[] = [];
  // oxlint-disable-next-line typescript/unbound-method -- put back as it was, and called with its port as this
  const original = MessagePort.prototype.postMessage;
  MessagePort.prototype.postMessage = function (this: MessagePort, message: unknown, ...rest: never[]) {
    traffic.push(message);
    return original.call(this, message, ...rest);
  };
  t.after(() => {
    MessagePort.prototype.postMessage = original;
  });
  return traffic;
}

async function setup(t: TestContext) {
  const server = new SpacesServer({ tickMs: 10 });
  t.after(() => server.stop());
  const opened = server.open({ rules: 'shared-state-v1', binary: true });
  const join = async (name: string): Promise<Space> => {
    const space = await spaces.join({ link: opened.link, WebSocket: server.WebSocket, binary: true, name });
    t.after(() => space.leave());
    return space;
  };
  const other = await join('Other');
  const host = await join('Host');
  const result = texts(newest(server.sockets).received)[0]?.result as { resume: string } | undefined;
  const resume = result?.resume ?? '';
  assert.ok(resume);
  return { server, opened, other, host, resume };
}

test('a frame joins the parent’s space over the bridge, with the same API and none of its secrets', async (t) => {
  const { opened, other, host, resume } = await setup(t);
  const traffic = portTraffic(t);
  const w = windows();
  t.after(setEnvironment({}));
  asParent(w);
  const end = spaces.bridge(w.element, host);
  asFrame(w);
  const framed = await spaces.join({ via: 'parent' });
  t.after(end);
  assert.deepEqual(
    [framed.id, framed.member, framed.leader, framed.local, framed.status, framed.rules, framed.limits],
    [host.id, host.member, host.leader, false, 'connected', host.rules, host.limits],
  );
  assert.deepEqual(framed.members, host.members);
  assert.deepEqual(framed.features, host.features);
  const lane = framed.binary;
  assert.ok(lane);

  // The handshake went to the parent's origin, the parent's own message to the opaque frame to '*'. The frame asked
  // at once and again on the parent's ready: the parent kept the port it gave first.
  assert.deepEqual(w.posted[0] && [w.posted[0].to, w.posted[0].target], ['frame', '*']);
  const hellos = w.posted.filter((p) => p.to === 'parent');
  assert.ok(hellos.length >= 1 && hellos.every((p) => p.target === 'http://app.test'));

  const heard: unknown[] = [];
  framed.on('message', (from, channel, data) => heard.push(['json', from, channel, data]));
  lane.on('message', (from, channel, bytes, reliable) => heard.push(['bin', from, channel, [...bytes], reliable]));
  const states: unknown[] = [];
  framed.on('state', (state) => states.push(state));
  const otherHeard: unknown[] = [];
  other.on('message', (from, channel, data) => otherHeard.push(['json', from, channel, data]));
  other.binary?.on('message', (from, channel, bytes) => otherHeard.push(['bin', from, channel, [...bytes]]));

  framed.act({ from: 'the frame' });
  framed.send('all', 5, 'hello from the frame');
  lane.send('all', 16, Uint8Array.of(1, 2));
  other.send(host.member.n, 6, 'to the frame');
  other.binary?.send(host.member.n, 17, Uint8Array.of(3));
  await until(() => heard.length === 2 && otherHeard.length === 2 && states.length > 0, 2000, 'both ways');
  assert.deepEqual(otherHeard, [
    ['json', 2, 5, 'hello from the frame'],
    ['bin', 2, 16, [1, 2]],
  ]);
  assert.deepEqual(heard, [
    ['json', 1, 6, 'to the frame'],
    ['bin', 1, 17, [3], true],
  ]);
  assert.deepEqual(states.at(-1), { [host.member.id]: { from: 'the frame' } });
  assert.deepEqual(framed.state, host.state);
  assert.ok((await framed.time()).time > 0);
  assert.deepEqual((await framed.resync()).state, host.state);
  assert.throws(() => framed.send('all', 300, 1), RangeError);

  const everything = JSON.stringify(traffic) + JSON.stringify(w.posted.map((p) => p.data));
  assert.ok(everything.length > 500, 'traffic was recorded');
  assert.equal(everything.includes(opened.invite), false, 'no invite');
  assert.equal(everything.includes(resume), false, 'no resume token');

  const closed = new Promise((done) => framed.on('closed', done));
  end();
  assert.deepEqual(await closed, { reason: 'detached', message: 'The page ended the bridge.', code: 0 });
  assert.equal(framed.status, 'disconnected');
  assert.equal(host.status, 'connected', 'the parent keeps its space');
});

test('the parent takes a handshake only from its frame’s window, and a frame that asked first gets in when the parent is ready', async (t) => {
  const { host } = await setup(t);
  const w = windows();
  t.after(setEnvironment({}));
  asFrame(w);
  const joining = spaces.join({ via: 'parent' }); // the parent isn't listening yet
  await wait(10);
  asParent(w);
  // Another frame of the same parent says hello first: it gets nothing.
  const stranger: WindowLike = { postMessage() {} };
  const { port1, port2 } = new MessageChannel();
  t.after(() => port1.close());
  let answered = false;
  port1.onmessage = () => {
    answered = true;
  };
  const end = spaces.bridge(w.element, host);
  t.after(end);
  w.parentFor(stranger).postMessage({ 'skalet.spaces': 'hello', version: 1, doc: 'x' }, '*', [port2]);
  const framed = await joining;
  await wait(20);
  assert.equal(answered, false);
  assert.equal(framed.member.n, host.member.n);
  assert.equal(w.listening.frame.size, 0, 'the frame stops listening once in');

  // Leaving from the frame leaves the parent's member: the parent's space ends, and so does the frame's.
  const closed = new Promise((done) => framed.on('closed', done));
  await framed.leave();
  assert.deepEqual(await closed, { reason: 'left', message: 'This member left.', code: 1000 });
  assert.equal(host.status, 'disconnected');
});

test('via parent is for a page in a frame', async (t) => {
  const top: WindowLike = { postMessage() {} };
  t.after(setEnvironment({ window: () => ({ ...top, parent: null }) }));
  await assert.rejects(spaces.join({ via: 'parent' }), /for a page in a frame/);
  await assert.rejects(spaces.join({ via: 'grandparent' as 'parent' }), /via is 'parent'/);
});

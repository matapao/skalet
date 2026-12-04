// spaces.bridge(): a parent page shares its space with a sandboxed frame over a MessageChannel. The frame gets the same
// API (state, acts, messages, the binary lane, resync, time, leave) and never a credential; the parent takes the
// handshake only from that frame's window; a frame that asks before the parent listens gets in when it says ready.
// What comes while no frame is in waits for it, within bounds; a framed leave ends the frame's view, not the place.
import assert from '../testing/assert.ts';
import { test, type TestContext } from '../testing/runner.ts';
import { Emitter } from './emitter.ts';
import { setEnvironment, type WindowLike } from './env.ts';
import { spaces, type BinaryListener, type Space, type SpaceEvents } from './index.ts';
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
  // nosemgrep: javascript.browser.security.wildcard-postmessage-configuration.wildcard-postmessage-configuration -- a test: a stranger's frame posting to anyone, which the bridge must refuse
  w.parentFor(stranger).postMessage({ 'skalet.spaces': 'hello', version: 1, doc: 'x' }, '*', [port2]);
  const framed = await joining;
  await wait(20);
  assert.equal(answered, false);
  assert.equal(framed.member.n, host.member.n);
  assert.equal(w.listening.frame.size, 0, 'the frame stops listening once in');
});

test('what comes before the frame is in waits for it; a framed leave ends the frame’s view alone, and its next page gets what came meanwhile', async (t) => {
  const { other, host } = await setup(t);
  const w = windows();
  t.after(setEnvironment({}));
  asParent(w);
  const left: string[] = [];
  const end = spaces.bridge(w.element, host, { onLeave: () => left.push('left') });
  t.after(end);
  const hostHeard: unknown[] = [];
  host.on('message', (_from, _channel, data) => hostHeard.push(data));
  host.binary?.on('message', (_from, channel) => hostHeard.push(channel));
  other.send(host.member.n, 6, 'before the frame');
  other.binary?.send(host.member.n, 17, Uint8Array.of(1));
  other.binary?.stream(host.member.n, 18, Uint8Array.of(2)); // unreliable: not kept
  await until(() => hostHeard.length === 3, 2000, 'the parent heard all three');

  asFrame(w);
  const framed = await spaces.join({ via: 'parent' });
  const heard: unknown[] = [];
  framed.on('message', (from, channel, data) => heard.push(['json', from, channel, data]));
  framed.binary?.on('message', (from, channel, bytes, reliable) =>
    heard.push(['bin', from, channel, [...bytes], reliable]),
  );
  await until(() => heard.length === 2, 2000, 'what waited');
  assert.deepEqual(heard, [
    ['json', 1, 6, 'before the frame'],
    ['bin', 1, 17, [1], true],
  ]);

  // The frame leaves, as sync() does when its page goes: the parent keeps its place and hears of it.
  const closed = new Promise((done) => framed.on('closed', done));
  await framed.leave();
  assert.deepEqual(await closed, {
    reason: 'left',
    message: 'This page left the space; the page around it stays.',
    code: 0,
  });
  await until(() => left.length === 1, 2000, 'onLeave');
  assert.equal(host.status, 'connected', 'the parent keeps its place');
  assert.equal(host.members.length, 2);

  // What comes now waits for the frame's next page.
  other.send(host.member.n, 7, 'while the frame was away');
  await until(() => hostHeard.length === 4, 2000, 'the parent heard it');
  const again = await spaces.join({ via: 'parent' });
  const heardAgain: unknown[] = [];
  again.on('message', (from, channel, data) => heardAgain.push([from, channel, data]));
  await until(() => heardAgain.length === 1, 2000, 'what waited for the next page');
  assert.deepEqual(heardAgain, [[1, 7, 'while the frame was away']]);
  assert.equal(again.member.n, host.member.n);
  await assert.rejects(again.handover(), { code: 'forbidden' });
  await assert.rejects(again.proof(), { code: 'forbidden' });
});

test('what waits for a frame is bounded: past 1024 messages the oldest goes, past 4 MiB the oldest binary one', async (t) => {
  const events = new Emitter<SpaceEvents>();
  const listeners: BinaryListener[] = [];
  const lane = {
    stats: { framesIn: 0, framesOut: 0, bytesIn: 0, bytesOut: 0, dropped: 0 },
    send() {},
    stream() {},
    flush() {},
    on: (_event: 'message', listener: BinaryListener) => {
      listeners.push(listener);
      return () => {};
    },
  };
  const member = { id: 'm1', n: 1, name: 'Host', role: 'participant', kind: 'person' } as const;
  const space: Space = {
    id: '0123456789ab',
    member,
    members: [{ ...member, connected: true, away: false }],
    state: null,
    leader: 1,
    rules: { id: null },
    local: false,
    status: 'connected',
    features: ['bin.v1'],
    binary: lane,
    limits: { jsonBytes: 16384, binaryBytes: 1 << 20, messagesPerSecond: 60 },
    on: (event, listener) => events.on(event, listener),
    act() {},
    send() {},
    resync: () => Promise.reject(new Error('none')),
    time: () => Promise.reject(new Error('none')),
    leave: () => Promise.resolve(),
    handover: () => Promise.reject(new Error('none')),
    proof: () => Promise.reject(new Error('none')),
  };
  const w = windows();
  t.after(setEnvironment({}));
  asParent(w);
  t.after(spaces.bridge(w.element, space));
  for (let i = 0; i < 1030; i++) events.emit('message', 2, 1, i);
  const mib = new Uint8Array(1 << 20);
  for (let i = 0; i < 5; i++) for (const fn of listeners) fn(2, 16 + i, mib, true);

  asFrame(w);
  const framed = await spaces.join({ via: 'parent' });
  const json: unknown[] = [],
    binary: number[] = [];
  framed.on('message', (_from, _channel, data) => json.push(data));
  framed.binary?.on('message', (_from, channel) => binary.push(channel));
  await until(() => binary.length === 4, 2000, 'what waited');
  // 1035 came: past 1024 the oldest went (0 to 10), and past 4 MiB the oldest binary one (16).
  assert.deepEqual([json.length, json[0], json.at(-1)], [1019, 11, 1029]);
  assert.deepEqual(binary, [17, 18, 19, 20]);
});

test('via parent is for a page in a frame', async (t) => {
  const top: WindowLike = { postMessage() {} };
  t.after(setEnvironment({ window: () => ({ ...top, parent: null }) }));
  await assert.rejects(spaces.join({ via: 'parent' }), /for a page in a frame/);
  await assert.rejects(spaces.join({ via: 'grandparent' as 'parent' }), /via is 'parent'/);
});

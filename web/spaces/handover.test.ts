// space.handover() and space.proof() (handover.v1, proof.v1): requests on the member's own connection, made only where
// the hello's result turned the feature on. A local space has neither, and a framed page never gets them
// (bridge.test.ts).
import assert from '../testing/assert.ts';
import { test, type TestContext } from '../testing/runner.ts';
import { spaces, type Space } from './index.ts';
import { SpacesServer } from './testing/server.ts';
import { memorySockets, type MemorySocket } from './testing/socket.ts';
import { newest, texts } from './testing/util.ts';

const SPACE = '0123456789ab',
  TICKET = 't'.repeat(32),
  PROOF = 'p'.repeat(32);
const member = { id: '00000000-0000-4000-8000-000000000001', n: 1, name: 'Kari', role: 'participant', kind: 'person' };

/** A Skalet with every feature the hello asks for, which answers space.handover and space.proof. */
function skalet() {
  return memorySockets((end) => {
    end.onmessage = (data) => {
      if (typeof data !== 'string') return;
      const m = JSON.parse(data) as { id?: number; method: string; params?: { features?: string[] } };
      const answer = (result: unknown) => end.send(JSON.stringify({ jsonrpc: '2.0', id: m.id, result }));
      if (m.method === 'space.hello') {
        answer({
          protocol: 1,
          features: m.params?.features ?? [],
          member,
          resume: 'r'.repeat(32),
          ack: 0,
          rules: { id: null },
          limits: { jsonBytes: 16384, binaryBytes: 65536, messagesPerSecond: 60 },
          time: Date.now(),
        });
        const members = [{ ...member, connected: true, away: false }];
        end.send(
          JSON.stringify({ jsonrpc: '2.0', method: 'space.state', params: { tick: 0, ack: 0, members, state: null } }),
        );
      } else if (m.method === 'space.handover') {
        answer({ ticket: TICKET, link: 'http://app.test/join#skalet.space=' + SPACE + '&skalet.ticket=' + TICKET });
      } else if (m.method === 'space.proof') answer({ proof: PROOF });
    };
    return 'skalet.spaces.v1.json';
  });
}

async function joined(
  t: TestContext,
  sockets: ReturnType<typeof memorySockets>,
  link: string,
): Promise<[Space, MemorySocket]> {
  const space = await spaces.join({ link, WebSocket: sockets.WebSocket });
  t.after(() => space.leave());
  return [space, newest(sockets.sockets)];
}

test('a member hands its own place over, and proves who it is, on its own connection', async (t) => {
  const [space, socket] = await joined(
    t,
    skalet(),
    'http://app.test/#skalet.space=' + SPACE + '&skalet.invite=' + 'i'.repeat(32),
  );
  assert.ok(space.features.includes('handover.v1') && space.features.includes('proof.v1'));
  assert.deepEqual(await space.handover(), {
    link: 'http://app.test/join#skalet.space=' + SPACE + '&skalet.ticket=' + TICKET,
    ticket: TICKET,
  });
  assert.equal(await space.proof(), PROOF);
  const asked = texts(socket.sent).map((m) => [m.method, 'params' in m]);
  assert.deepEqual(asked.slice(1), [
    ['space.handover', false],
    ['space.proof', false],
  ]);
});

test('a Skalet that turned neither on is asked for neither, and a local space has neither', async (t) => {
  const server = new SpacesServer({ tickMs: 10 });
  t.after(() => server.stop());
  const opened = server.open({});
  const [space, socket] = await joined(t, server, opened.link);
  assert.equal(space.features.includes('handover.v1'), false);
  await assert.rejects(space.handover(), { name: 'SpaceError', code: 'unsupported' });
  await assert.rejects(space.proof(), { name: 'SpaceError', code: 'unsupported' });
  assert.equal(texts(socket.sent).length, 1, 'only the hello went');

  const alone = await spaces.join({ link: 'http://app.test/' });
  await assert.rejects(alone.handover(), { name: 'SpaceError', code: 'unsupported' });
  await assert.rejects(alone.proof(), { name: 'SpaceError', code: 'unsupported' });
  await alone.leave();
});

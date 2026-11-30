// Invariant 1: a send uses exactly the bytes the person saw. The adapter's verify and its send are given the packet as
// it was approved, parsed from its stored row and frozen through: a change either of them tries is refused, and what
// leaves is what was approved, destination, content and every attachment's bytes.
import assert from 'node:assert/strict';
import test from 'node:test';
import { createApp } from '@skalet/core';
import { memoryDatabase, request, text, withClient } from './support.mjs';
import { graph, packet, pending, use } from './support-approval.mjs';

/** Each change an adapter might make to a packet, as it would make it: whether each one took. */
function tamper(where, write) {
  const tried = [];
  for (const [what, change] of [
    ['the destination', () => (write.destination = 'elsewhere')],
    ['the content', () => (write.content.message = 'changed')],
    ["an attachment's bytes", () => (write.files[0].base64 = Buffer.from('other bytes').toString('base64'))],
    ['a file added', () => write.files.push({ name: 'more.txt', mediaType: 'text/plain', base64: 'eA==' })],
  ]) {
    try {
      change();
      tried.push(String(where) + ' changed ' + String(what));
    } catch (error) {
      tried.push(String(where) + ' was refused ' + String(what) + ': ' + String(error.constructor.name));
    }
  }
  return tried;
}

test('what leaves is exactly what the person approved: verify and send are each refused any change to the packet', async (t) => {
  const sent = [];
  const tried = [];
  const app = createApp({
    database: memoryDatabase(t),
    adapters: new Map([
      [
        'delivery',
        {
          prepare: async (_run, args) => packet(String(args.message)),
          verify: async (_run, write) => tried.push(...tamper('verify', write)),
          send: async (_run, write) => {
            tried.push(...tamper('send', write));
            sent.push(JSON.stringify(write));
            return text('delivered');
          },
        },
      ],
    ]),
    platform: {
      allowed: () => true,
      launch: (_spec, connect) =>
        withClient(connect, async (client) => {
          const call = use(client, 'k-tamper');
          const id = await pending(app);
          await app.human.approve('alice', id);
          await call;
          return text('done');
        }),
    },
  });
  assert.deepEqual(await app.start(request(app.publish(graph))), text('done'));
  assert.deepEqual(sent, [JSON.stringify(packet('review me'))], 'the bytes sent are the bytes approved');
  assert.equal(tried.length, 8);
  for (const line of tried) assert.match(line, /was refused .*: TypeError$/);
});

test('a verify that changes the packet without catching its refusal stops the send: nothing leaves, and the approval still waits', async (t) => {
  let sends = 0;
  const app = createApp({
    database: memoryDatabase(t),
    adapters: new Map([
      [
        'delivery',
        {
          prepare: async (_run, args) => packet(String(args.message)),
          verify: async (_run, write) => {
            write.destination = 'normalized.example';
          },
          send: async () => {
            sends++;
            return text('delivered');
          },
        },
      ],
    ]),
    platform: {
      allowed: () => true,
      launch: (_spec, connect) =>
        withClient(connect, async (client) => {
          use(client, 'k-normalize').catch(() => {});
          const id = await pending(app);
          await assert.rejects(app.human.approve('alice', id), TypeError);
          assert.equal(app.human.review('alice', id).state, 'pending');
          return text('done');
        }),
    },
  });
  assert.deepEqual(await app.start(request(app.publish(graph))), text('done'));
  assert.equal(sends, 0);
});

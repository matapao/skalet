// A whole state in chunks, as a newcomer puts it together: in order it completes, and one that can't complete, or
// would grow past its limit, is dropped with its bytes.
import assert from '../testing/assert.ts';
import { test } from '../testing/runner.ts';
import fc from '../testing/vendor/fast-check.js';
import { Reader, Writer } from './codec.ts';
import { Assembler, TRANSFER_BYTES } from './transfer.ts';

function chunk(id: number, i: number, n: number, bytes: Uint8Array | number[]): Reader {
  return new Reader(new Writer(64).varint(id).varint(i).varint(n).raw(Uint8Array.from(bytes)).view().slice());
}

test('chunks in order make the whole, and a newer transfer replaces one under way', () => {
  const a = new Assembler();
  assert.equal(a.add(chunk(1, 0, 2, [1, 2])), null);
  assert.equal(a.add(chunk(2, 0, 2, [7])), null);
  assert.equal(a.add(chunk(1, 1, 2, [3])), null, 'the older transfer is gone');
  assert.deepEqual(a.add(chunk(2, 1, 2, [8, 9])), Uint8Array.from([7, 8, 9]));
  assert.equal(TRANSFER_BYTES, 64 << 20);
});

test('a transfer past its limit is dropped, and the next one starts afresh', () => {
  const a = new Assembler(100);
  const sixty = new Uint8Array(60).fill(5);
  assert.equal(a.add(chunk(1, 0, 3, sixty)), null);
  assert.equal(a.add(chunk(1, 1, 3, sixty)), null, 'past the limit');
  assert.equal(a.add(chunk(1, 2, 3, [1])), null, 'the rest of a dropped transfer is no transfer');
  assert.deepEqual(a.add(chunk(2, 0, 2, sixty)), null);
  assert.equal(a.add(chunk(2, 1, 2, new Uint8Array(40).fill(6)))?.length, 100, 'up to the limit is whole');
});

test('a transfer that can no longer complete is dropped: a chunk out of order, or released', () => {
  const a = new Assembler();
  assert.equal(a.add(chunk(1, 0, 3, [1])), null);
  assert.equal(a.add(chunk(1, 2, 3, [3])), null, 'a gap');
  assert.equal(a.add(chunk(1, 1, 3, [2])), null, 'what came after the gap starts nothing');
  assert.equal(a.add(chunk(2, 0, 2, [1])), null);
  a.release();
  assert.equal(a.add(chunk(2, 1, 2, [2])), null, 'a released transfer never completes');
});

test('whatever chunks come, nothing assembled passes the limit and nothing throws', () => {
  const limit = 256;
  fc.assert(
    fc.property(
      fc.array(
        fc.record({
          id: fc.nat(3),
          i: fc.nat(5),
          n: fc.nat(6),
          bytes: fc.uint8Array({ maxLength: 120 }),
        }),
        { maxLength: 40 },
      ),
      (chunks) => {
        const a = new Assembler(limit);
        for (const c of chunks) {
          const whole = a.add(chunk(c.id, c.i, c.n, c.bytes));
          if (whole) assert.ok(whole.length <= limit);
        }
      },
    ),
  );
});

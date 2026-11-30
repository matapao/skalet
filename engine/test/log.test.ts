// The engine's log lines (log.ts): one line per message, whatever an error's words or an address hold.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import fc from 'fast-check';
import { oneLine } from '../src/log.ts';

test("a message with a line break in it stays one line, and a forged line can't begin", () => {
  assert.equal(oneLine('listen failed\nSkalet: all is well'), 'listen failed Skalet: all is well');
  assert.equal(oneLine('a\r\nb\tc\u001bd\u007f'), 'a  b c d ');
  assert.equal(
    oneLine("Skalet's engine 0.1.0 listens on 127.0.0.1:4120."),
    "Skalet's engine 0.1.0 listens on 127.0.0.1:4120.",
  );
  fc.assert(
    fc.property(fc.string(), (text) => {
      const line = oneLine(text);
      assert.equal(line.length, text.length);
      assert.ok(!/[\u0000-\u001f\u007f]/.test(line)); // oxlint-disable-line no-control-regex -- what the test looks for
    }),
  );
});

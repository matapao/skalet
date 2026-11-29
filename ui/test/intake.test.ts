// A tool's answer as MCP gives it becomes a result as it is: its structured content, or its text read as JSON, or its
// text; its pictures of the kinds the window draws, within their bounds; and whether the call failed. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { memoryResults, resultFromMcp } from '../src/index.js';

const call = { server: 'accounts', tool: 'list_invoices', input: { status: 'open' } };
const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);

test('structured content, JSON in text, plain text, pictures within bounds, and a failure', () => {
  const rows = [{ number: 'INV-2026-0412', amount: 31050 }];
  assert.deepEqual(
    resultFromMcp(call, {
      content: [{ type: 'text', text: 'One invoice is open.' }],
      structuredContent: { invoices: rows },
    }),
    { ...call, text: 'One invoice is open.', value: { invoices: rows }, images: [] },
    'structured content first',
  );
  assert.deepEqual(
    resultFromMcp(call, { content: [{ type: 'text', text: JSON.stringify(rows) }] }).value,
    rows,
    'else the text as JSON',
  );
  const plain = resultFromMcp(call, {
    content: [
      { type: 'text', text: 'Nothing is open.' },
      { type: 'text', text: 'Checked at 09:00.' },
    ],
  });
  assert.deepEqual(
    [plain.text, 'value' in plain],
    ['Nothing is open.\nChecked at 09:00.', false],
    'else the text alone',
  );
  const pictures = resultFromMcp(
    call,
    {
      content: [
        { type: 'image', mimeType: 'image/png', data: PNG.toString('base64') },
        { type: 'image', mimeType: 'image/svg+xml', data: PNG.toString('base64') }, // a kind the window draws only from a page
        { type: 'image', mimeType: 'image/png', data: 'not base64!' },
        { type: 'image', mimeType: 'image/png', data: PNG.toString('base64') },
      ],
    },
    { pictures: 1 },
  );
  assert.deepEqual(
    pictures.images.map((i) => [i.mime, Buffer.from(i.data).equals(PNG)]),
    [['image/png', true]],
  );
  assert.equal(
    resultFromMcp(
      call,
      { content: [{ type: 'image', mimeType: 'image/png', data: PNG.toString('base64') }] },
      { bytes: 10 },
    ).images.length,
    0,
    'within the bytes',
  );
  const failed = resultFromMcp(call, { content: [{ type: 'text', text: 'The service is down.' }], isError: true });
  assert.equal(failed.error, true);
  const results = memoryResults(fs.mkdtempSync(path.join(os.tmpdir(), 'intake-')));
  const kept = results.add(failed);
  assert.deepEqual(
    [kept.server, kept.tool, kept.text, kept.error],
    ['accounts', 'list_invoices', 'The service is down.', true],
    'added as it is',
  );
  assert.equal(
    results.add(
      resultFromMcp(call, { content: [{ type: 'image', mimeType: 'image/png', data: PNG.toString('base64') }] }),
    ).images.length,
    1,
  );
});

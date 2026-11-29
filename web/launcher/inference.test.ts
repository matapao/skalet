// What the Inference settings work out with no page (inference-choices.ts): which runtimes an endpoint serves, the
// models each runtime may be given, Claude Code's label on models that aren't Claude, as Skalet itself says it
// (internal/inference: Supported), the choices an app's form sends, and the guides, each with an address and what it
// serves.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import fc from 'fast-check';
import { appBody, GUIDES, NOT_SUPPORTED, optionsFor, serves, supportedOn, type Endpoint } from './inference-choices.ts';

const endpoint = (id: string, formats: Endpoint['formats'], models: string[]): Endpoint => ({
  id,
  name: id + ' name',
  url: 'http://127.0.0.1:11434',
  key: false,
  formats,
  models: models.map((m) => ({ id: m })),
  checkedAt: '2026-11-29T00:00:00Z',
});
const both = endpoint('aaaaaaaaaa', { anthropicMessages: true, openaiResponses: true, chatCompletions: true }, [
  'qwen3-coder:30b',
]);
const claude = endpoint('bbbbbbbbbb', { anthropicMessages: true, openaiResponses: false, chatCompletions: false }, [
  'claude-sonnet-4-5',
]);
const chat = endpoint('cccccccccc', { anthropicMessages: false, openaiResponses: false, chatCompletions: true }, [
  'mlx-model',
]);

test('an endpoint serves the runtimes whose format it speaks, and one with only Chat Completions serves neither', () => {
  assert.equal(serves(both.formats), 'Serves Claude Code and Codex.');
  assert.match(serves(claude.formats), /^Serves Claude Code/);
  assert.match(serves({ anthropicMessages: false, openaiResponses: true, chatCompletions: false }), /^Serves Codex/);
  assert.match(serves(chat.formats), /only OpenAI Chat Completions, which neither runtime speaks/);
  assert.match(serves({ anthropicMessages: false, openaiResponses: false, chatCompletions: false }), /nothing either/);
});

test("each runtime may be given the models of endpoints that speak its format; Claude Code's on others aren't supported", () => {
  const endpoints = [both, claude, chat];
  assert.deepEqual(optionsFor('codex', endpoints), [
    { endpoint: 'aaaaaaaaaa', endpointName: 'aaaaaaaaaa name', model: 'qwen3-coder:30b', supported: true },
  ]);
  assert.deepEqual(
    optionsFor('claude-code', endpoints).map((o) => [o.model, o.supported]),
    [
      ['qwen3-coder:30b', false],
      ['claude-sonnet-4-5', true],
    ],
  );
  assert.equal(NOT_SUPPORTED, 'Not supported by Anthropic');
  // As internal/inference's Supported says it: a model whose id starts with "claude", in any case, is Claude's.
  for (const [model, supported] of [
    ['claude-sonnet-4-5', true],
    ['Claude-Opus-5', true],
    ['anthropic/claude-x', false],
    ['qwen3-coder:30b', false],
  ] as const)
    assert.equal(supportedOn('claude-code', model), supported, model);
  fc.assert(fc.property(fc.string(), (model) => supportedOn('codex', model)));
});

test("an app's form sends each runtime's allowed models, and its default only when it is one of them", () => {
  const qwen = { endpoint: 'aaaaaaaaaa', model: 'qwen3-coder:30b' };
  const sonnet = { endpoint: 'bbbbbbbbbb', model: 'claude-sonnet-4-5' };
  assert.deepEqual(
    appBody({ 'claude-code': { allowed: [qwen, sonnet], default: sonnet }, codex: { allowed: [], default: null } }),
    {
      runtimes: { 'claude-code': { allowed: [qwen, sonnet], default: sonnet }, codex: { allowed: [], default: null } },
    },
  );
  assert.deepEqual(appBody({ codex: { allowed: [qwen], default: sonnet } }), {
    runtimes: { codex: { allowed: [qwen], default: null } },
  });
});

test('each guide gives an address to add, what it serves, and what agents need of it', () => {
  assert.ok(GUIDES.length >= 8);
  for (const g of GUIDES) {
    assert.ok(g.name && g.address && g.serves && g.notes, g.name);
    if (g.address.startsWith('http')) assert.match(g.address, /^http:\/\/127\.0\.0\.1:\d+$/, g.name);
  }
});

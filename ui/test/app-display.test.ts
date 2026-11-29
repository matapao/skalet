// What the display answers of an MCP App itself, as MCP Apps' AppBridge answers it: its initialization in the
// protocol it asked for (the current one otherwise), checked as ext-apps' own schema checks it; a ping; the display mode
// (inline alone); its size, within bounds; and what changed in its host context since it was told, those fields alone.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import { McpUiInitializeResultSchema } from '@modelcontextprotocol/ext-apps/app-bridge';
import {
  contextChanges,
  displayAnswer,
  HOST_CAPABILITIES,
  HOST_INFO,
  hostContextOf,
  initializeParams,
  localeOf,
  MAX_HEIGHT,
  MIN_HEIGHT,
  protocolFor,
} from '../src/app-display.js';
import { APPS_PROTOCOL, LEGACY_APPS_PROTOCOL } from '../src/app-rpc.js';

const told = hostContextOf(
  { theme: 'light', locale: 'nb-NO', width: 600 },
  { '--font-text-md-size': '15px' },
  'Europe/Oslo',
);

test('a host context says the theme, the language, the width and the style variables, and an initialization is answered with it', () => {
  assert.deepEqual(told, {
    styles: { variables: { '--font-text-md-size': '15px' } },
    theme: 'light',
    displayMode: 'inline',
    availableDisplayModes: ['inline'],
    containerDimensions: { width: 600, maxHeight: MAX_HEIGHT },
    locale: 'nb-NO',
    timeZone: 'Europe/Oslo',
    platform: 'desktop',
  });
  assert.deepEqual(Object.keys(hostContextOf({ theme: 'dark', width: 1 }, {}, 'UTC')).sort(), [
    'availableDisplayModes',
    'containerDimensions',
    'displayMode',
    'platform',
    'theme',
    'timeZone',
  ]);
  const answer = displayAnswer({ jsonrpc: '2.0', id: 1, method: 'ui/initialize' }, told, APPS_PROTOCOL);
  assert.ok(answer && 'result' in answer);
  assert.deepEqual(answer.result, {
    protocolVersion: APPS_PROTOCOL,
    hostCapabilities: HOST_CAPABILITIES,
    hostInfo: HOST_INFO,
    hostContext: told,
  });
  assert.equal(McpUiInitializeResultSchema.safeParse(answer.result).success, true, "ext-apps' own schema takes it");
});

test("an app's initialization takes the protocol's defaults for what early apps leave out, and is refused when it is not the protocol's", () => {
  assert.deepEqual(initializeParams(undefined), {
    protocolVersion: APPS_PROTOCOL,
    appInfo: { name: 'app', version: 'unknown' },
    appCapabilities: {},
  });
  assert.equal(initializeParams({ protocolVersion: LEGACY_APPS_PROTOCOL })?.protocolVersion, LEGACY_APPS_PROTOCOL);
  assert.equal(initializeParams({ protocolVersion: 7 }), undefined);
  assert.equal(initializeParams({ appInfo: 'me' }), undefined);
  assert.equal(protocolFor(LEGACY_APPS_PROTOCOL), LEGACY_APPS_PROTOCOL);
  assert.equal(protocolFor('2099-01-01'), APPS_PROTOCOL, 'an app that asks for another is answered in the current one');
});

test('a ping and the display mode are answered; a size sets the frame within bounds; a request the display does not know is refused', () => {
  const answer = (method: string, params?: Record<string, unknown>, id?: number) =>
    displayAnswer(
      { jsonrpc: '2.0', method, ...(id === undefined ? {} : { id }), ...(params ? { params } : {}) },
      told,
      APPS_PROTOCOL,
    );
  assert.deepEqual(answer('ping', undefined, 1), { result: {} });
  assert.deepEqual(answer('ui/request-display-mode', { mode: 'fullscreen' }, 2), { result: { mode: 'inline' } });
  assert.deepEqual(answer('ui/request-display-mode', { mode: 'huge' }, 3), {
    error: { code: -32602, message: 'Invalid params for ui/request-display-mode: mode: Invalid input' },
  });
  assert.deepEqual(answer('ui/notifications/size-changed', { height: 5000 }), { height: MAX_HEIGHT });
  assert.deepEqual(answer('ui/notifications/size-changed', { width: 10, height: 12 }), { height: MIN_HEIGHT });
  assert.deepEqual(answer('ui/notifications/size-changed', { height: 300 }), { height: 300 });
  assert.equal(answer('ui/notifications/size-changed', { height: 0 }), undefined);
  assert.equal(answer('ui/notifications/size-changed', { width: 10 }), undefined, 'a width alone sets nothing');
  assert.equal(answer('ui/notifications/size-changed', { height: 'tall' }), undefined);
  assert.equal(answer('ui/notifications/size-changed', { width: Number.NaN, height: 300 }), undefined);
  assert.equal(answer('ui/notifications/initialized'), undefined, 'other notifications ask nothing of the display');
  assert.deepEqual(answer('ui/notifications/size-changed', undefined, 4), {
    error: { code: -32601, message: 'Method not found' },
  });
});

test('what changed in a host context is told alone; a frame out of sight tells no width; nothing changed tells nothing', () => {
  assert.equal(contextChanges(told, { theme: 'light', locale: 'nb-NO', width: 600 }), undefined);
  assert.deepEqual(contextChanges(told, { theme: 'dark', locale: 'nb-NO', width: 600 }), { theme: 'dark' });
  assert.deepEqual(contextChanges(told, { theme: 'light', locale: 'en-GB', width: 600 }), { locale: 'en-GB' });
  assert.deepEqual(contextChanges(told, { theme: 'light', locale: 'nb-NO', width: 420 }), {
    containerDimensions: { width: 420, maxHeight: MAX_HEIGHT },
  });
  assert.equal(contextChanges(told, { theme: 'light', locale: 'nb-NO', width: 0 }), undefined);
  assert.equal(contextChanges(told, { theme: 'light', width: 600 }), undefined, 'a language gone says nothing new');
  assert.equal(localeOf('en-gb'), 'en-GB');
  assert.equal(localeOf('not a tag!'), undefined);
  assert.equal(localeOf(''), undefined);
  assert.equal(localeOf(7), undefined);
});

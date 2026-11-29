// The choice, for each connector, of the UI its calls show: its provider's own MCP App ('native', the default), one
// registered with skalet/ui ({ registered: id }), or none ('off'). A wrong choice is said, and never shows another UI.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fc from 'fast-check';
import {
  choiceFor,
  choicesProblems,
  uiForCall,
  uiRegistry,
  type RegisteredUi,
  type UiChoice,
} from '../src/connector-ui.js';
import { BASIC_CATALOG } from '../src/catalog-id.js';

const tool = (name: string, uri?: string) => ({ name, ...(uri ? { _meta: { ui: { resourceUri: uri } } } : {}) });
const invoices: RegisteredUi = {
  id: 'invoice-card',
  connector: 'books',
  tools: ['get_invoice'],
  kind: 'a2ui',
  catalogIds: [BASIC_CATALOG],
  surface: (call) => [
    { version: 'v0.9', createSurface: { surfaceId: `invoice-${call.tool}`, catalogId: BASIC_CATALOG } },
  ],
};
const board: RegisteredUi = {
  id: 'issue-board',
  connector: 'tracker',
  kind: 'mcp-app',
  uri: 'ui://host/issue-board',
  html: () => '<!doctype html><p>board</p>',
};
const registry = uiRegistry([invoices, board]);

test("a connector named in no choice shows its provider's own app: the ui:// resource its tool names, or none", () => {
  const listed = tool('list_issues', 'ui://tracker/issues');
  assert.deepEqual(
    uiForCall({ connector: 'tracker', tool: 'list_issues', listedTool: listed, choices: {}, registry }),
    {
      source: 'native',
      uri: 'ui://tracker/issues',
    },
  );
  assert.equal(
    uiForCall({ connector: 'tracker', tool: 'list_issues', listedTool: tool('list_issues'), choices: {}, registry }),
    undefined,
  );
  assert.equal(
    uiForCall({ connector: 'tracker', tool: 'list_issues', choices: {}, registry }),
    undefined,
    'not listed',
  );
  assert.equal(
    uiForCall({ connector: 'tracker', tool: 'other', listedTool: listed, choices: {}, registry }),
    undefined,
    'the listing of another tool says nothing of this one',
  );
  assert.equal(
    uiForCall({
      connector: 'tracker',
      tool: 'web',
      listedTool: tool('web', 'https://example.com/app'),
      choices: {},
      registry,
    }),
    undefined,
    'an address that is not ui:// is no app',
  );
  // a choice is the connector's own: one inherited from Object.prototype is none
  assert.equal(choiceFor({}, 'toString'), 'native');
});

test('a registered choice shows the UI registered for that connector, for the tools it names; off shows none', () => {
  const listed = tool('get_invoice', 'ui://books/invoice');
  const choices = { books: { registered: 'invoice-card' }, tracker: 'off' } as const;
  assert.deepEqual(uiForCall({ connector: 'books', tool: 'get_invoice', listedTool: listed, choices, registry }), {
    source: 'registered',
    ui: invoices,
  });
  assert.equal(uiForCall({ connector: 'books', tool: 'list_payments', choices, registry }), undefined, 'not its tool');
  assert.equal(
    uiForCall({
      connector: 'tracker',
      tool: 'list_issues',
      listedTool: tool('list_issues', 'ui://t/i'),
      choices,
      registry,
    }),
    undefined,
  );
  const all = uiForCall({
    connector: 'tracker',
    tool: 'anything',
    choices: { tracker: { registered: 'issue-board' } },
    registry,
  });
  assert.equal(all?.source === 'registered' && all.ui.id, 'issue-board', 'a UI that names no tools is for all of them');
});

test('a registered id that names no UI, a UI registered for another connector, and a choice that is none of the three are refused', () => {
  assert.throws(
    () =>
      uiForCall({ connector: 'books', tool: 'get_invoice', choices: { books: { registered: 'nothing' } }, registry }),
    /^Error: No UI is registered as nothing \(the choice for books\)$/,
  );
  assert.throws(
    () =>
      uiForCall({
        connector: 'books',
        tool: 'get_invoice',
        choices: { books: { registered: 'issue-board' } },
        registry,
      }),
    /^Error: The UI issue-board is registered for tracker, not books$/,
  );
  for (const wrong of ['on', null, {}, { registered: '' }, { registered: 'invoice-card', also: 1 }, 3])
    assert.throws(
      () => uiForCall({ connector: 'books', tool: 'x', choices: { books: wrong as UiChoice }, registry }),
      /is not 'native', 'off' or \{ registered: id \}/,
      JSON.stringify(wrong),
    );
  assert.deepEqual(
    choicesProblems(
      { books: { registered: 'issue-board' }, tracker: 'native', mail: 'off', crm: { registered: 'x' } },
      registry,
    ),
    ['The UI issue-board is registered for tracker, not books', 'No UI is registered as x (the choice for crm)'],
  );
});

test('the registry refuses an id given twice, a UI without its connector, an app not at ui://, and a surface without catalogs', () => {
  assert.throws(() => uiRegistry([invoices, invoices]), /registered twice/);
  assert.throws(() => uiRegistry([{ ...board, connector: '' }]), /needs the connector/);
  assert.throws(() => uiRegistry([{ ...board, id: '' }]), /needs its id/);
  assert.throws(() => uiRegistry([{ ...board, uri: 'https://host/board' }]), /needs a ui:\/\/ address/);
  assert.throws(() => uiRegistry([{ ...invoices, catalogIds: [] }]), /needs the catalogs/);
  assert.throws(() => uiRegistry([{ ...invoices, tools: [''] }]), /names its tools/);
  assert.throws(
    () => uiRegistry([{ ...board, kind: 'page' } as unknown as RegisteredUi]),
    /neither an MCP App nor an A2UI surface/,
  );
  assert.equal(registry.size, 2);
  assert.deepEqual(registry.forConnector('books'), [invoices]);
  assert.deepEqual(registry.forConnector('nobody'), []);
});

test("for any connector, tool and choice: 'off' never shows a UI, a registered choice never the provider's own, and 'native' never a registered one", () => {
  const connectors = ['books', 'tracker', 'mail'];
  const choice = fc.oneof(
    fc.constant<UiChoice>('native'),
    fc.constant<UiChoice>('off'),
    fc.constantFrom('invoice-card', 'issue-board', 'nothing').map((registered): UiChoice => ({ registered })),
  );
  fc.assert(
    fc.property(
      fc.constantFrom(...connectors),
      fc.constantFrom('get_invoice', 'list_issues', 'send'),
      fc.option(fc.constantFrom('ui://books/invoice', 'ui://tracker/issues', 'https://x.example/app'), {
        nil: undefined,
      }),
      fc.dictionary(fc.constantFrom(...connectors), choice),
      (connector, name, uri, choices) => {
        const listedTool = tool(name, uri);
        const mine = choiceFor(choices, connector);
        let shown;
        try {
          shown = uiForCall({ connector, tool: name, listedTool, choices, registry });
        } catch {
          assert.ok(typeof mine === 'object', 'only a registered choice can be wrong');
          return;
        }
        if (mine === 'off') assert.equal(shown, undefined);
        else if (mine === 'native') {
          assert.notEqual(shown?.source, 'registered');
          if (shown?.source === 'native') assert.equal(shown.uri, uri);
        } else {
          assert.notEqual(shown?.source, 'native');
          if (shown?.source === 'registered') {
            assert.equal(shown.ui.id, mine.registered);
            assert.equal(shown.ui.connector, connector);
          }
        }
      },
    ),
    { numRuns: 500 },
  );
});

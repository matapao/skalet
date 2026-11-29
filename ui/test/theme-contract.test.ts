// The theme as a contract a host styles by: every colour the blocks draw with is a token (none written in), every token
// they use is said in THEME_TOKENS with a light and a dark value, and what a host may rely on is said (STABLE). In
// Chromium, a chart and a map take a host's tokens and the mode pinned, and a view in a shadow root is dressed in the
// theme there. All synthetic.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { Page as BrowserPage } from 'playwright';
import { startUi, memoryResults, type Shown } from '../src/index.js';
import { BLOCKS_CSS } from '../src/renderer/blocks-css.js';
import { WEEK_CSS } from '../src/renderer/blocks/week-css.js';
import { THEME_CSS } from '../src/renderer/theme.js';
import { STABLE, THEME_TOKENS } from '../src/renderer/tokens.js';
import { chromium, mcpClient, shellServer } from './helpers.js';

test('the blocks draw with tokens alone, and every token they use is said, with a light and a dark value for each colour', () => {
  const blocks = (BLOCKS_CSS + WEEK_CSS).replace(/var\(--[\w-]+,[^)]*\)/g, 'var()'); // a fallback inside var() is no colour of its own
  assert.deepEqual(blocks.match(/#[0-9a-f]{3,8}\b|rgba?\(/gi) ?? [], [], 'no colour written in');
  const used = new Set([...(THEME_CSS + BLOCKS_CSS + WEEK_CSS).matchAll(/var\((--(?:v|ui)-[\w-]+)/g)].map((m) => m[1]));
  const said = new Set(Object.keys(THEME_TOKENS)),
    series = /^--v-series-[1-8]$/;
  const unsaid = [...used].filter((t) => !said.has(t) && !series.test(t) && !/^--ui-(bar-height|page-h)$/.test(t));
  assert.deepEqual(unsaid, [], 'every token used is said');
  const light = THEME_CSS.slice(THEME_CSS.indexOf('.ui-theme{'), THEME_CSS.indexOf('}')),
    dark = THEME_CSS.slice(THEME_CSS.indexOf('.ui-theme[data-theme="dark"]{'));
  for (const token of [
    '--v-good',
    '--v-bad',
    '--v-mark',
    '--v-inserted',
    '--v-deleted',
    '--v-level-notice',
    '--v-level-warning',
    '--v-level-critical',
    '--v-series-1',
    '--v-series-8',
    '--v-chart-grid',
    '--v-chart-axis',
    '--v-scrim',
    '--v-paper',
    '--v-on-accent',
    '--v-accent-wash',
  ])
    assert.ok(
      light.includes(`${token}:`) && dark.slice(0, dark.indexOf('}')).includes(`${token}:`),
      `${token} light and dark`,
    );
  assert.deepEqual(STABLE.classes, ['ui-theme']);
  assert.deepEqual(STABLE.attributes, [
    'data-theme',
    'data-view',
    'data-panel',
    'data-row',
    'data-node',
    'data-field',
    'data-ui-part',
    'data-ui-path',
  ]);
  assert.deepEqual(STABLE.parts, ['root', 'title', 'subtitle', 'panels', 'tabs', 'suggestions', 'hooks', 'p_<panel>']);
  assert.equal(STABLE.tokens.length, Object.keys(THEME_TOKENS).length);
});

test("in Chromium, a chart and a map take a host's tokens and the mode pinned, and a view in a shadow root is dressed there", async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'theme-contract-'));
  const results = memoryResults(dir);
  const sums = results.add({
    server: 'accounts',
    tool: 'totals',
    value: [
      { month: 'Oct', total: 31050 },
      { month: 'Nov', total: 19800 },
    ],
  }).id;
  const sites = results.add({
    server: 'ops',
    tool: 'sites',
    value: [
      { name: 'Lager', lat: 60.39, lon: 5.32, kind: 'store' },
      { name: 'Kai', lat: 60.4, lon: 5.31, kind: 'quay' },
    ],
  }).id;
  const uiKit = await startUi({ waitMs: 300 });
  const shown: Shown[] = [];
  const ui = uiKit.open({ results, dir }, { onView: (v) => shown.push(v) });
  const { mcp, json } = await mcpClient(ui.url);
  const server = await shellServer(import.meta.dirname, 'app.html'),
    browser = await chromium.launch();
  try {
    await json('show_view', {
      name: 'look',
      title: 'Look',
      panels: [
        { id: 'c', card: 'bar-chart', from: sums, x: 'month', y: 'total' },
        { id: 'm', card: 'map', from: sites, map: { group: 'kind' } },
      ],
    });
    const page: BrowserPage = await browser.newPage({ viewport: { width: 1000, height: 900 } });
    await page.goto(server.url);
    const chart = async (tokens: Record<string, string>, dark: boolean) => {
      await page.evaluate(
        ([v, t, d]: readonly [Shown, Record<string, string>, boolean]) => window.app.mountThemed(v, t, d),
        [shown.at(-1)!, tokens, dark] as const,
      );
      const svgOf = () => {
        const src = document.querySelector<HTMLImageElement>('#view ui-chart img')?.src ?? '';
        return src.startsWith('data:image/svg+xml;base64,')
          ? new TextDecoder().decode(Uint8Array.from(atob(src.split(',')[1]), (c) => c.charCodeAt(0)))
          : '';
      };
      // the window's own drawing of it, at its width, in its theme: not the server's first image, in its own colours
      await page.waitForFunction(() => {
        const src = document.querySelector<HTMLImageElement>('#view ui-chart img')?.src ?? '';
        const svg = src.startsWith('data:image/svg+xml;base64,')
          ? new TextDecoder().decode(Uint8Array.from(atob(src.split(',')[1]), (c) => c.charCodeAt(0)))
          : '';
        return svg.includes('.f0{fill:') && !svg.includes('prefers-color-scheme');
      });
      return page.evaluate(svgOf);
    };
    const own = await chart({ series1: '#ff00aa' }, false);
    assert.match(own, /\.f0\{fill:#ff00aa\}/, "the host's first series");
    assert.doesNotMatch(own, /prefers-color-scheme/, "the theme's colours, not the chart's own");
    assert.match(await chart({}, true), /\.g\{stroke:#2c2c2a\}/, 'the dark grid, as the mode pinned');
    assert.match(
      await chart({ series1: 'red;}</style><script>' }, false),
      /\.f0\{fill:#2a78d6\}/,
      'a token that is no colour never reaches the chart',
    );
    const fill = await page.evaluate(
      () => getComputedStyle(document.querySelector('#view .vb-map circle, #view .vb-map path')!).fill,
    );
    assert.ok(
      fill.includes('42, 120, 214') || fill.includes('2a78d6'),
      `the map's first series as the theme has it: ${fill}`,
    );
    await page.evaluate(([v]: readonly [Shown]) => window.app.mountThemed(v, { series1: '#00aa55' }, false), [
      shown.at(-1)!,
    ] as const);
    await page.waitForFunction(() =>
      getComputedStyle(document.querySelector('#view .vb-map circle, #view .vb-map path')!).fill.includes('0, 170, 85'),
    );
    // a view in a shadow root of the host's: the theme is there too
    await page.evaluate((v: Shown) => window.app.mountInShadow(v), shown.at(-1)!);
    const inShadow = await page.evaluate(() => {
      const inner = document.getElementById('view')!.shadowRoot!.getElementById('inner')!;
      return {
        pane: getComputedStyle(inner).getPropertyValue('--v-pane').trim(),
        font: getComputedStyle(inner).fontFamily,
      };
    });
    assert.equal(inShadow.pane, '#fcfcfb');
    assert.match(inShadow.font, /system-ui/);
    await page.close();
  } finally {
    await browser.close();
    server.close();
    await mcp.close();
    ui.close();
    await uiKit.close();
  }
});

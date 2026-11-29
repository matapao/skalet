// Builds the engine into internal/engine/dist/engine.mjs, which Skalet embeds and installs as an app of its own: one
// ESM file for Node 24 with Skalet's core inside, its packages' licence comments kept and their licences at its end. The build
// is committed, so a plain `go build` makes a whole Skalet; `--check` builds into a temporary folder and fails when the
// committed build differs, as the repository's scripts/build.mjs does, which CI runs. Two things stay out of it:
// - Anthropic's Claude Agent SDK, whose terms forbid passing it on: a stand-in takes its place, which runs the SDK the
//   engine fetches on its first Claude Code turn (src/claude-sdk.ts), the version the core is made for, with the hash
//   engine/pnpm-lock.yaml holds for it, which the build writes in;
// - the Codex CLI, @openai/codex, with its binaries: the core runs the Codex the device has.
import { build } from 'esbuild';
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';

const engine = path.resolve(import.meta.dirname, '..');
const target = path.resolve(engine, '..', 'internal', 'engine', 'dist', 'engine.mjs');
const check = process.argv.includes('--check');

const CLAUDE_SDK = '@anthropic-ai/claude-agent-sdk';
const BANNER =
  "// Skalet's engine, built from engine/ by engine/scripts/build.mjs: change engine/src and run pnpm build there.";
/** What stands in for the Claude Agent SDK: the core takes only `query` from it, and gets the SDK src/claude-sdk.ts loaded. */
const STAND_IN = `export function query(options) {
  const sdk = globalThis[Symbol.for('skalet.claude-agent-sdk')];
  if (!sdk) throw new Error("Claude Code's SDK isn't loaded: the engine loads it before each Claude Code turn.");
  return sdk.query(options);
}
`;
/** What is never in the bundle, wherever it is imported from: the SDK's own modules, and the Codex CLI. */
const OUT = /^@anthropic-ai\/claude-agent-sdk\/|^@openai\/codex(?:\/|$)/;
/** A file of one of those, had one come in some other way. */
const HELD_OUT = /node_modules\/(?:@anthropic-ai\/claude-agent-sdk|@openai\/codex)\//;
/** A package's licence file, and the characters a tracked file may not hold (scripts/check-security.mjs). */
const LICENCE_FILE = /^(?:licen[cs]e|copying)(?:\.(?:md|txt))?$/i;
const HIDDEN = /[\p{Cf}\p{Default_Ignorable_Code_Point}\u2028\u2029]/gu;

/** @type {import('esbuild').Plugin} */
const outOfTheBundle = {
  name: 'out-of-the-bundle',
  setup(b) {
    b.onResolve({ filter: /^@anthropic-ai\/claude-agent-sdk$/ }, () => ({ path: CLAUDE_SDK, namespace: 'stand-in' }));
    b.onLoad({ filter: /.*/, namespace: 'stand-in' }, () => ({ contents: STAND_IN, loader: 'js' }));
    b.onResolve({ filter: OUT }, ({ path: name, importer }) => ({
      errors: [{ text: `${name}, which ${importer} imports, stays out of the engine's bundle.` }],
    }));
  },
};

/** The Claude Agent SDK the core is made for, with the sha512 hash core/pnpm-lock.yaml holds for its tarball: the
 *  engine links the core (link:../core), whose own install brings its dependencies. */
function claudeSdkPin() {
  const own = path.join(engine, '..', 'core');
  const core = JSON.parse(readFileSync(path.join(own, 'package.json'), 'utf8'));
  /** @type {unknown} */
  const version = core.dependencies?.[CLAUDE_SDK];
  const lockfile = readFileSync(path.join(own, 'pnpm-lock.yaml'), 'utf8');
  const entry = `\n  '${CLAUDE_SDK}@${String(version)}':\n    resolution: {integrity: `;
  const at = lockfile.indexOf(entry);
  const integrity =
    at < 0 ? undefined : /^sha512-[A-Za-z0-9+/]{86}==(?=\})/.exec(lockfile.slice(at + entry.length))?.[0];
  if (typeof version !== 'string' || !/^\d+\.\d+\.\d+$/.test(version) || !integrity)
    throw new Error(
      `core/pnpm-lock.yaml holds no sha512 hash for ${CLAUDE_SDK} ${String(version)}, which the core takes.`,
    );
  return { version, integrity };
}

/**
 * The licences of the packages the bundle holds, by the paths of their files esbuild read: each one's name, version,
 * licence and its licence file, in one comment, as nothing else in the bundle keeps them.
 * @param {string[]} inputs
 */
function licences(inputs) {
  const folders = new Set();
  for (const input of inputs) {
    const at = input.lastIndexOf('node_modules/');
    if (at < 0) continue;
    const [first = '', second = ''] = input.slice(at + 'node_modules/'.length).split('/');
    folders.add(input.slice(0, at) + 'node_modules/' + (first.startsWith('@') ? `${first}/${second}` : first));
  }
  const notices = [...folders].map((folder) => {
    const dir = path.join(engine, folder);
    const manifest = JSON.parse(readFileSync(path.join(dir, 'package.json'), 'utf8'));
    const file = readdirSync(dir)
      .filter((name) => LICENCE_FILE.test(name))
      .sort()[0];
    const text = file ? readFileSync(path.join(dir, file), 'utf8') : '(The package holds no licence file.)';
    const licence =
      typeof manifest.license === 'string' ? manifest.license : (manifest.license?.type ?? 'no licence named');
    return `${manifest.name} ${manifest.version} (${licence})\n\n${text
      .replace(/^\uFEFF/, '')
      .replace(/\r\n?/g, '\n')
      .trim()}`;
  });
  const lines = [
    'The packages this bundle holds, and their licences.',
    '',
    ...notices.sort().join('\n\n---\n\n').split('\n'),
  ];
  const comment = lines.map((line) => (line ? ` * ${line}` : ' *')).join('\n');
  const safe = comment
    .replaceAll('*/', '*\\/')
    .replace(HIDDEN, (c) => `\\u${(c.codePointAt(0) ?? 0).toString(16).padStart(4, '0')}`);
  return `\n/*!\n${safe}\n */\n`;
}

/** @param {string} outfile */
async function bundle(outfile) {
  const result = await build({
    absWorkingDir: engine,
    entryPoints: ['src/main.ts'],
    outfile,
    bundle: true,
    format: 'esm',
    platform: 'node',
    target: 'node24',
    legalComments: 'eof',
    banner: { js: BANNER },
    define: { SKALET_CLAUDE_SDK: JSON.stringify(claudeSdkPin()) },
    plugins: [outOfTheBundle],
    metafile: true,
    write: false,
    logLevel: 'warning',
  });
  const inputs = Object.keys(result.metafile.inputs);
  const held = inputs.filter((input) => HELD_OUT.test(input));
  if (held.length) throw new Error(`The bundle holds what stays out of it: ${held.join(', ')}`);
  const [output] = result.outputFiles;
  if (!output) throw new Error('esbuild wrote no bundle.');
  mkdirSync(path.dirname(outfile), { recursive: true });
  writeFileSync(outfile, output.text + licences(inputs));
}

if (check) {
  const temporary = mkdtempSync(path.join(tmpdir(), 'skalet-engine-'));
  try {
    const built = path.join(temporary, 'engine.mjs');
    await bundle(built);
    if (!existsSync(target) || !readFileSync(built).equals(readFileSync(target))) {
      console.error(
        'internal/engine/dist/engine.mjs is not the build of engine/: run pnpm build in engine/ and commit it.',
      );
      process.exitCode = 1;
    }
  } finally {
    rmSync(temporary, { recursive: true, force: true });
  }
} else {
  await bundle(target);
}

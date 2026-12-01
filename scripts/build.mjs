// Builds web/ into internal/webui/dist, which the Go binary embeds: one folder for each variant of the build
// (dist/full, dist/first), each with its own launcher, whose entry imports the parts that variant carries, and the
// pages of those parts only. The build is committed, so `go install` and a plain `go build` make a whole Skalet
// without Node; `--check` builds into a temporary folder and fails when the committed build differs, which CI runs.
// `--variant full|first` builds that one only.
import { build } from 'esbuild';
import { cpSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';

const root = path.resolve(import.meta.dirname, '..');
const target = path.join(root, 'internal', 'webui', 'dist');
const check = process.argv.includes('--check');

/** Each variant's pages, by folder, and the entry of each: the launcher's is the variant's own (web/launcher/<variant>.ts),
 *  which starts it with that variant's parts; the door, the guests' page, is the network part's, which full carries. */
const VARIANTS = {
  full: { launcher: 'web/launcher/full.ts', door: 'web/door/main.ts' },
  first: { launcher: 'web/launcher/first.ts' },
};
/** Modules every app's front serves at /.skalet/<name>.js: the Spaces SDK and @skalet/net, once they exist. */
const MODULES = [
  ['spaces', 'web/spaces/index.ts'],
  ['net', 'web/net/index.ts'],
].filter(([, entry]) => existsSync(path.join(root, entry)));

const asked =
  process.argv.find((arg) => arg.startsWith('--variant='))?.slice('--variant='.length) ??
  (process.argv.includes('--variant') ? process.argv[process.argv.indexOf('--variant') + 1] : undefined);
if (asked !== undefined && !Object.hasOwn(VARIANTS, asked)) {
  throw new Error(`No variant ${asked}: ${Object.keys(VARIANTS).join(' or ')}.`);
}
const variants = asked === undefined ? Object.keys(VARIANTS) : [asked];

async function buildVariant(out, pages) {
  rmSync(out, { recursive: true, force: true });
  for (const [page, entry] of Object.entries(pages)) {
    const dir = path.join(out, page);
    mkdirSync(dir, { recursive: true });
    cpSync(path.join(root, 'web', page, 'index.html'), path.join(dir, 'index.html'));
    await build({
      entryPoints: {
        app: path.join(root, entry),
        'app.css-bundle': path.join(root, 'web', page, 'app.css'),
      },
      outdir: dir,
      bundle: true,
      format: 'esm',
      target: 'es2022',
      platform: 'browser',
      legalComments: 'none',
      logLevel: 'warning',
      loader: { '.css': 'css' },
    });
    cpSync(path.join(dir, 'app.css-bundle.css'), path.join(dir, 'app.css'));
    rmSync(path.join(dir, 'app.css-bundle.css'));
  }
  for (const [name, entry] of MODULES) {
    await build({
      entryPoints: [path.join(root, entry)],
      outfile: path.join(out, name + '.js'),
      bundle: true,
      format: 'esm',
      target: 'es2022',
      platform: 'browser',
      legalComments: 'eof',
      logLevel: 'warning',
    });
  }
}

async function buildInto(out) {
  for (const variant of variants) await buildVariant(path.join(out, variant), VARIANTS[variant]);
}

function listing(dir, base = dir) {
  return readdirSync(dir)
    .flatMap((name) => {
      const full = path.join(dir, name);
      return statSync(full).isDirectory() ? listing(full, base) : [path.relative(base, full)];
    })
    .filter((name) => !name.endsWith('.gitkeep'))
    .sort((a, b) => a.localeCompare(b, 'en'));
}

if (check) {
  const temporary = mkdtempSync(path.join(tmpdir(), 'skalet-web-'));
  try {
    await buildInto(temporary);
    const differs = variants.some((variant) => {
      const built = listing(path.join(temporary, variant));
      const committed = existsSync(path.join(target, variant)) ? listing(path.join(target, variant)) : [];
      return (
        built.length !== committed.length ||
        built.some(
          (name, i) =>
            name !== committed[i] ||
            !readFileSync(path.join(temporary, variant, name)).equals(readFileSync(path.join(target, variant, name))),
        )
      );
    });
    if (differs) {
      console.error('internal/webui/dist is not the build of web/: run pnpm build and commit it.');
      process.exitCode = 1;
    }
  } finally {
    rmSync(temporary, { recursive: true, force: true });
  }
} else {
  await buildInto(target);
}

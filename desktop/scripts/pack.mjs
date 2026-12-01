// Packs the desktop shell with electron-builder, for macOS on this Mac's processor. --dir makes a local bundle for
// testing (out/mac-arm64/Skalet.app, or out/mac/ on Intel), signed ad hoc. Without --dir it makes a zip and a dmg,
// which need a Developer ID Application identity and notarization credentials.
// The bundle holds the shell's main process (in app.asar) and, in Resources/skalet, the skalet binary for this Mac
// (stage.mjs), of the variant asked for: --variant first, the variant people use first, or full, the default. Build
// first: the binary in the repository (go build -o bin/skalet ./cmd/skalet, or pnpm build:binaries [--variant first]
// darwin/arm64), then pnpm build here.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { stageSkalet } from './stage.mjs';

const dir = process.argv.includes('--dir');
const asked = process.argv.includes('--variant') ? process.argv[process.argv.indexOf('--variant') + 1] : 'full';
if (asked !== 'full' && asked !== 'first') throw new Error(`--variant is full or first, not ${String(asked)}.`);
/** @type {'full' | 'first'} */
const variant = asked;
const DESKTOP = path.join(import.meta.dirname, '..');
const REPO = path.join(DESKTOP, '..');
const out = path.join(DESKTOP, 'out');
const stage = path.join(out, 'stage');
const require = createRequire(import.meta.url);
const { build, Platform, Arch } = require('electron-builder');

if (process.platform !== 'darwin') throw new Error('The desktop shell is packed on a Mac for now.');
if (!fs.existsSync(path.join(DESKTOP, 'dist', 'src', 'main.js')))
  throw new Error('The shell is not built: run pnpm build here first.');

let identity = null; // a --dir bundle is signed ad hoc below
if (!dir) {
  if (!process.env.APPLE_KEYCHAIN_PROFILE && !process.env.APPLE_ID && !process.env.APPLE_API_KEY)
    throw new Error('A release needs notarization credentials. Use --dir for a local test bundle.');
  const identities = execFileSync('security', ['find-identity', '-v', '-p', 'codesigning'], { encoding: 'utf8' });
  identity = /([A-F0-9]{40}) "Developer ID Application: /.exec(identities)?.[1] ?? null;
  if (!identity) throw new Error('A release needs a Developer ID Application signing identity.');
}

fs.rmSync(out, { recursive: true, force: true });
const cpu = process.arch === 'arm64' ? 'arm64' : 'x64';
const binary = stageSkalet(path.join(stage, 'skalet'), REPO, { os: 'darwin', cpu, variant });
console.log(`skalet: ${path.relative(process.cwd(), binary)}`);

const electronDir = path.dirname(require.resolve('electron/package.json'));
const config = {
  appId: 'app.skalet.desktop',
  productName: 'Skalet',
  directories: { output: out },
  files: ['dist/src/**/*', 'package.json'],
  extraResources: [
    { from: path.join(stage, 'skalet'), to: 'skalet' },
    { from: path.join(REPO, 'LICENSE'), to: 'LICENSE.txt' },
    // Electron's and Chromium's, which a copied Electron distribution keeps beside its app.
    { from: path.join(electronDir, 'dist', 'LICENSE'), to: 'LICENSE.electron.txt' },
    { from: path.join(electronDir, 'dist', 'LICENSES.chromium.html'), to: 'LICENSES.chromium.html' },
  ],
  asar: true,
  npmRebuild: false,
  nodeGypRebuild: false,
  electronVersion: require('electron/package.json').version,
  electronDist: path.join(electronDir, 'dist'),
  mac: {
    category: 'public.app-category.developer-tools',
    type: 'distribution',
    identity,
    notarize: !dir,
  },
  publish: null,
};
const targets = Platform.MAC.createTarget(dir ? ['dir'] : ['zip', 'dmg'], cpu === 'arm64' ? Arch.arm64 : Arch.x64);
await build({ projectDir: DESKTOP, targets, config, publish: 'never' });

const bundle = path.join(out, cpu === 'arm64' ? 'mac-arm64' : 'mac', 'Skalet.app');
// Electron's own default app, which a copied Electron distribution keeps: the bundle runs its app.asar only.
fs.rmSync(path.join(bundle, 'Contents', 'Resources', 'default_app.asar'), { force: true });
if (dir) execFileSync('codesign', ['--force', '--deep', '--sign', '-', bundle], { stdio: 'inherit' });
execFileSync('codesign', ['--verify', '--deep', '--strict', bundle], { stdio: 'inherit' });
fs.rmSync(stage, { recursive: true, force: true });
const size = execFileSync('du', ['-sh', bundle], { encoding: 'utf8' }).split('\t')[0];
console.log(`built: ${path.relative(process.cwd(), bundle)} (${size})`);

// Cross-compiles skalet into bin/, one static binary per target, with the committed web build inside.
// Usage: node scripts/build-binaries.mjs [os/arch[/arm]]...   (none: this machine's, as bin/skalet)
// Examples: linux/arm64 (Raspberry Pi 3, 4 and 5 on a 64-bit system), linux/arm/7 (Pi 2), linux/arm/6 (Pi Zero and 1),
// darwin/arm64, windows/amd64. A target's binary is bin/skalet-<os>-<arch>[v<arm>][.exe]: linux/arm/7 is
// skalet-linux-armv7, as Docker's TARGETARCH and TARGETVARIANT name it, which the Dockerfile copies.
// SKALET_VERSION, when set, becomes the binary's version (internal/version).
import { execFileSync } from 'node:child_process';
import path from 'node:path';

const root = path.resolve(import.meta.dirname, '..');
const OSES = new Set(['linux', 'darwin', 'windows']);
const ARCHES = new Set(['amd64', 'arm64', 'arm']);
const ARMS = new Set(['6', '7']);

/** A target's environment and binary name, or why it is not one. */
function target(spec) {
  if (!spec) return { env: {}, name: 'skalet' };
  const [goos = '', goarch = '', goarm = '', ...rest] = spec.split('/');
  if (
    !OSES.has(goos) ||
    !ARCHES.has(goarch) ||
    rest.length ||
    (goarch === 'arm') !== (goarm !== '') ||
    (goarm && (goos !== 'linux' || !ARMS.has(goarm)))
  )
    throw new Error(
      `${spec}: a target is os/arch, or linux/arm/6 or linux/arm/7; os is linux, darwin or windows, arch amd64, arm64 or arm.`,
    );
  const env = { GOOS: goos, GOARCH: goarch, ...(goarm ? { GOARM: goarm } : {}) };
  return { env, name: `skalet-${goos}-${goarch}${goarm ? 'v' + goarm : ''}${goos === 'windows' ? '.exe' : ''}` };
}

const version = process.env.SKALET_VERSION;
if (version !== undefined && !/^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$/.test(version))
  throw new Error(`SKALET_VERSION ${version} is not a version such as 0.2.0.`);
const ldflags = '-s -w' + (version ? ` -X skalet.app/skalet/internal/version.Version=${version}` : '');
const specs = process.argv.slice(2);
for (const spec of specs.length ? specs : ['']) {
  const { env, name } = target(spec);
  const out = path.join('bin', name);
  // No cgo: every binary is static, as the distroless image and a bare Pi want.
  execFileSync('go', ['build', '-trimpath', '-ldflags=' + ldflags, '-o', out, './cmd/skalet'], {
    cwd: root,
    stdio: 'inherit',
    env: { ...process.env, CGO_ENABLED: '0', ...env },
  });
  console.log(out);
}

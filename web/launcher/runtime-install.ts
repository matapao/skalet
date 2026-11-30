// What a runtime's card offers of its maker's own installer, which Skalet runs as it is, as the user Skalet runs as
// (internal/runtimes: Install): to install it while it is missing, how an install goes while it runs, why one didn't
// finish, and that one did. No page: runtimes.ts draws it.

/** The last install from the launcher, as Skalet answers it: how it goes and the end of what the installer said. */
export type InstallRun = { state: 'running' | 'done' | 'failed'; said: string; error: string | null };

/** What the card's install depends on, of what Skalet says of a runtime. */
export type Installable = {
  name: string;
  program: string | null;
  maker: string;
  installable: boolean;
  installRun: InstallRun | null;
};

/** What the card shows of the install: nothing, the offer, the install under way, why it failed, or that it worked. */
export type InstallStep =
  | { kind: 'none' }
  | { kind: 'offer'; label: string; note: string }
  | { kind: 'running'; text: string; said: string }
  | { kind: 'failed'; error: string; said: string; label: string; note: string }
  | { kind: 'done'; text: string };

/** The line under the offer: the maker's own installer, which Skalet doesn't change. */
export const installNote = (maker: string) => `Skalet runs ${maker}'s own installer, as ${maker} publishes it.`;

export function installStep(runtime: Installable): InstallStep {
  const run = runtime.installRun;
  if (run?.state === 'running')
    return {
      kind: 'running',
      text: `Installing ${runtime.name} with ${runtime.maker}'s own installer…`,
      said: run.said,
    };
  if (runtime.program) {
    if (run?.state === 'done') return { kind: 'done', text: `Installed with ${runtime.maker}'s own installer.` };
    return { kind: 'none' };
  }
  if (!runtime.installable) return { kind: 'none' };
  if (run?.state === 'failed')
    return {
      kind: 'failed',
      error: run.error ?? "The install didn't finish.",
      said: run.said,
      label: 'Try again',
      note: installNote(runtime.maker),
    };
  return { kind: 'offer', label: `Install ${runtime.name}`, note: installNote(runtime.maker) };
}

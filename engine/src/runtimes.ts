// The runtimes the engine runs turns on, Claude Code and Codex, each through a core runtime: whether each is ready,
// as its runtime's health says, and the models and efforts each offers.
import type { ModelTier, Runtime, RuntimeHealth } from '@skalet/core/runtime';

export type RuntimeId = 'claude-code' | 'codex';

/** The runtimes, in the order the sidebar lists them. */
export const RUNTIME_IDS: readonly RuntimeId[] = ['claude-code', 'codex'];

/** How long a runtime's status stands before its runtime is asked again: a page that reloads asks it once. */
const STATUS_MS = 3000;
/** The most of a runtime's own words a status carries: a line or two in the settings. */
const DETAIL_CHARS = 300;
/** What a runtime that can't be checked says. */
const UNAVAILABLE = 'Unavailable on this device';

/** The model tiers every runtime takes, the core's, and the reasoning efforts each offers. */
const TIERS: { value: ModelTier; name: string }[] = [
  { value: 'fast', name: 'Fast' },
  { value: 'balanced', name: 'Balanced' },
  { value: 'strong', name: 'Strong' },
];
const EFFORT_NAMES: Record<string, string> = {
  minimal: 'Minimal',
  low: 'Low',
  medium: 'Medium',
  high: 'High',
  xhigh: 'Extra high',
  max: 'Max',
};
const EFFORTS: Record<RuntimeId, readonly string[]> = {
  'claude-code': ['low', 'medium', 'high', 'xhigh', 'max'],
  codex: ['minimal', 'low', 'medium', 'high', 'xhigh', 'max'],
};

export const isRuntimeId = (value: string): value is RuntimeId => RUNTIME_IDS.some((id) => id === value);
export const isTier = (value: string): value is ModelTier => TIERS.some((tier) => tier.value === value);
export const effortsOf = (id: RuntimeId): readonly string[] => EFFORTS[id];

interface Common {
  id: RuntimeId;
  name: string;
  /** What a turn is told while the runtime isn't signed in: the words its runtime was given. */
  signIn: string;
  /** What a turn needs first, such as the Claude Agent SDK on the first Claude Code turn; it may throw. */
  prepare?: (signal: AbortSignal) => Promise<unknown>;
}

/** A runtime with the runtime its turns run on; or one Skalet didn't hand over, and why it can't run. */
export type LocalRuntime = Common & ({ runtime: Runtime } | { unavailable: string });

export interface Status {
  ready: boolean;
  /** Found and new enough, but not signed in: the owner signs in on Skalet's settings. */
  signIn: boolean;
  detail?: string;
}

interface Choice {
  value: string;
  name: string;
}
interface Setting {
  currentValue: string;
  options: Choice[];
}

/** A runtime as GET /runtimes gives it. */
export type RuntimeView = { id: RuntimeId; name: string } & Status & { model: Setting; effort?: Setting };

/**
 * A runtime's status from its runtime's health: ready; not signed in; found but not one that runs here, in its
 * runtime's words; and anything else unavailable. One its runtime didn't find says so in the words it was given.
 */
export function statusOf(health: RuntimeHealth | null): Status {
  if (!health) return { ready: false, signIn: false, detail: UNAVAILABLE };
  if (health.ok) return { ready: true, signIn: false };
  if (health.fix === 'login') return { ready: false, signIn: true };
  if ((health.program && !health.fix) || health.fix === 'find')
    return { ready: false, signIn: false, detail: health.detail.slice(0, DETAIL_CHARS) };
  return { ready: false, signIn: false, detail: UNAVAILABLE };
}

/** Why a turn can't run on a runtime that isn't ready: the words for its sign-in, or what its status says. */
export function refusal(local: LocalRuntime, status: Status): string {
  if (status.signIn) return local.signIn;
  return status.detail ?? `${local.name} is unavailable on this device.`;
}

/** The models and efforts a runtime offers: none chosen means the runtime's own default. */
function settingsOf(id: RuntimeId): { model: Setting; effort?: Setting } {
  const efforts = EFFORTS[id];
  return {
    model: { currentValue: '', options: TIERS.map(({ value, name }) => ({ value, name })) },
    ...(efforts.length
      ? {
          effort: {
            currentValue: '',
            options: efforts.map((value) => ({ value, name: EFFORT_NAMES[value] ?? value })),
          },
        }
      : {}),
  };
}

interface Checked {
  status: Promise<Status>;
  /** When its runtime answered: until then, those who ask wait for the same answer. */
  at?: number;
}

export class Runtimes {
  private readonly list: readonly LocalRuntime[];
  private readonly checked = new Map<RuntimeId, Checked>();

  constructor(list: readonly LocalRuntime[]) {
    this.list = list;
  }

  get(id: RuntimeId): LocalRuntime | undefined {
    return this.list.find((local) => local.id === id);
  }

  /** Its status: asked of its runtime at most every STATUS_MS, one question at a time. */
  status(local: LocalRuntime): Promise<Status> {
    if ('unavailable' in local) return Promise.resolve({ ready: false, signIn: false, detail: local.unavailable });
    const cached = this.checked.get(local.id);
    if (cached && (cached.at === undefined || Date.now() - cached.at < STATUS_MS)) return cached.status;
    const checked: Checked = { status: local.runtime.health(false).then(statusOf, () => statusOf(null)) };
    void checked.status.then(() => {
      checked.at = Date.now();
    });
    this.checked.set(local.id, checked);
    return checked.status;
  }

  /** Its status is asked again next time: after a run that failed, which a sign-in that ended may explain. */
  forget(id: RuntimeId): void {
    this.checked.delete(id);
  }

  async views(): Promise<RuntimeView[]> {
    return Promise.all(
      this.list.map(async (local) => ({
        id: local.id,
        name: local.name,
        ...(await this.status(local)),
        ...settingsOf(local.id),
      })),
    );
  }
}

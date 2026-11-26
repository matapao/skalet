// The harnesses the engine runs turns on, Claude Code and Codex, each through a Celler runtime: whether each is ready,
// as its runtime's health says (mapped as Zirbel's local harnesses map it), and the models and efforts each offers.
import type { ModelTier, Runtime, RuntimeHealth } from 'celler/harness';

export type HarnessId = 'claude-code' | 'codex';

/** The harnesses, in the order the sidebar lists them. */
export const HARNESS_IDS: readonly HarnessId[] = ['claude-code', 'codex'];

/** How long a harness's status stands before its runtime is asked again (Zirbel's local harnesses: 3 s). */
const STATUS_MS = 3000;
/** The most of a runtime's own words a status carries (Zirbel's: 300 characters). */
const DETAIL_CHARS = 300;
/** What a harness that can't be checked says, as Zirbel's say it. */
const UNAVAILABLE = 'Unavailable on this device';

/** The model tiers every harness takes, Celler's, and the reasoning efforts each offers (Zirbel's model settings). */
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
const EFFORTS: Record<HarnessId, readonly string[]> = {
  'claude-code': ['low', 'medium', 'high', 'xhigh', 'max'],
  codex: ['minimal', 'low', 'medium', 'high', 'xhigh', 'max'],
};

export const isHarnessId = (value: string): value is HarnessId => HARNESS_IDS.some((id) => id === value);
export const isTier = (value: string): value is ModelTier => TIERS.some((tier) => tier.value === value);
export const effortsOf = (id: HarnessId): readonly string[] => EFFORTS[id];

interface Common {
  id: HarnessId;
  name: string;
  /** What a turn is told while the harness isn't signed in: the words its runtime was given. */
  signIn: string;
  /** What a turn needs first, such as the Claude Agent SDK on the first Claude Code turn; it may throw. */
  prepare?: (signal: AbortSignal) => Promise<unknown>;
}

/** A harness with the runtime its turns run on; or one Skalet didn't hand over, and why it can't run. */
export type Harness = Common & ({ runtime: Runtime } | { unavailable: string });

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

/** A harness as GET /harnesses gives it. */
export type HarnessView = { id: HarnessId; name: string } & Status & { model: Setting; effort?: Setting };

/**
 * A harness's status from its runtime's health, as Zirbel's local harnesses map it: ready; not signed in; found but not
 * one that runs here, in its runtime's words; and anything else unavailable. One its runtime didn't find says so in the
 * words it was given (Zirbel's says only that it is unavailable).
 */
export function statusOf(health: RuntimeHealth | null): Status {
  if (!health) return { ready: false, signIn: false, detail: UNAVAILABLE };
  if (health.ok) return { ready: true, signIn: false };
  if (health.fix === 'login') return { ready: false, signIn: true };
  if ((health.program && !health.fix) || health.fix === 'find')
    return { ready: false, signIn: false, detail: health.detail.slice(0, DETAIL_CHARS) };
  return { ready: false, signIn: false, detail: UNAVAILABLE };
}

/** Why a turn can't run on a harness that isn't ready: the words for its sign-in, or what its status says. */
export function refusal(harness: Harness, status: Status): string {
  if (status.signIn) return harness.signIn;
  return status.detail ?? `${harness.name} is unavailable on this device.`;
}

/** The models and efforts a harness offers: none chosen means the harness's own default. */
function settingsOf(id: HarnessId): { model: Setting; effort?: Setting } {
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

export class Harnesses {
  private readonly list: readonly Harness[];
  private readonly checked = new Map<HarnessId, Checked>();

  constructor(list: readonly Harness[]) {
    this.list = list;
  }

  get(id: HarnessId): Harness | undefined {
    return this.list.find((harness) => harness.id === id);
  }

  /** Its status: asked of its runtime at most every STATUS_MS, one question at a time. */
  status(harness: Harness): Promise<Status> {
    if ('unavailable' in harness) return Promise.resolve({ ready: false, signIn: false, detail: harness.unavailable });
    const cached = this.checked.get(harness.id);
    if (cached && (cached.at === undefined || Date.now() - cached.at < STATUS_MS)) return cached.status;
    const checked: Checked = { status: harness.runtime.health(false).then(statusOf, () => statusOf(null)) };
    void checked.status.then(() => {
      checked.at = Date.now();
    });
    this.checked.set(harness.id, checked);
    return checked.status;
  }

  /** Its status is asked again next time: after a run that failed, which a sign-in that ended may explain. */
  forget(id: HarnessId): void {
    this.checked.delete(id);
  }

  async views(): Promise<HarnessView[]> {
    return Promise.all(
      this.list.map(async (harness) => ({
        id: harness.id,
        name: harness.name,
        ...(await this.status(harness)),
        ...settingsOf(harness.id),
      })),
    );
  }
}

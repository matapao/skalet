// The desktop app's window setups as the launcher shows them (setups-bar.ts; desktop/src/setups.ts): whole
// arrangements of its panes, one shown at a time, single (one page at a time) or multi (split, with places for apps).
// What the shell says of them, taken only as it should be, and what the launcher asks of them. No DOM, so its tests
// run on plain Node.

type SetupKind = 'single' | 'multi';
type SetupView = { id: string; name: string; kind: SetupKind };
type BarAt = 'top' | 'bottom';
/** The setups, the one shown, the one shown at start ('last': the last one used), and where the bar of open apps sits. */
export type SetupsView = { list: SetupView[]; current: string; start: string; bar: BarAt };
/** What the launcher asks of the setups, as the shell reads it (desktop/src/setups.ts' readSetupAction). */
export type SetupAction =
  | { do: 'show'; setup: string }
  | { do: 'add'; kind: SetupKind }
  | { do: 'rename'; setup: string; name: string }
  | { do: 'move'; setup: string; to: number }
  | { do: 'remove'; setup: string };

/** The most setups taken from the shell, and the longest name: its own bounds (MAX_SETUPS, NAME_CHARS there). */
const MOST = 9;
const NAME_CHARS = 32;
const ID = /^w[1-9]\d{0,2}$/;

export const NO_SETUPS: SetupsView = { list: [], current: '', start: 'last', bar: 'top' };

const field = (value: unknown, name: string): unknown =>
  typeof value === 'object' && value !== null ? Reflect.get(value, name) : undefined;

/** The setups as the shell tells them, taken only as they should be: else none, as a shell from before setups says. */
export function readSetups(value: unknown): SetupsView {
  const list = field(value, 'list');
  if (!Array.isArray(list) || list.length === 0 || list.length > MOST) return NO_SETUPS;
  const read: SetupView[] = [];
  for (const each of list as unknown[]) {
    const id = field(each, 'id');
    const name = field(each, 'name');
    const kind = field(each, 'kind');
    if (typeof id !== 'string' || !ID.test(id) || read.some((setup) => setup.id === id)) return NO_SETUPS;
    if (typeof name !== 'string' || name.length === 0 || name.length > NAME_CHARS) return NO_SETUPS;
    if (kind !== 'single' && kind !== 'multi') return NO_SETUPS;
    read.push({ id, name, kind });
  }
  const current = field(value, 'current');
  const start = field(value, 'start');
  const bar = field(value, 'bar');
  const known = (id: unknown): id is string => read.some((setup) => setup.id === id);
  if (!known(current)) return NO_SETUPS;
  return {
    list: read,
    current,
    start: start === 'last' || known(start) ? start : 'last',
    bar: bar === 'bottom' ? 'bottom' : 'top',
  };
}

/** A setup moved one place up (-1) or down (1): what the shell is asked, or nothing past either end. */
export function moveBy(setups: SetupsView, id: string, by: -1 | 1): SetupAction | undefined {
  const at = setups.list.findIndex((setup) => setup.id === id);
  const to = at + by;
  return at >= 0 && to >= 0 && to < setups.list.length ? { do: 'move', setup: id, to } : undefined;
}

/** Whether another setup can be added: fewer than the shell's bound. */
export const canAdd = (setups: SetupsView) => setups.list.length < MOST;

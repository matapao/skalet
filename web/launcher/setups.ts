// The workspace's window setups as the launcher shows them (setups-bar.ts; layout/setups.ts): whole
// arrangements of its panes, one shown at a time, single (one page at a time) or multi (split, with places for apps).
// What the controller reports of them, taken only as it should be, and what the launcher asks of them.

type SetupKind = 'single' | 'multi';
type SetupView = { id: string; name: string; kind: SetupKind };
type BarAt = 'top' | 'bottom';
/** The setups, the one shown, the one shown at start ('last': the last one used), and where the bar of open apps sits. */
export type SetupsView = { list: SetupView[]; current: string; start: string; bar: BarAt };
/** What the launcher asks of the setups, as browser-layout.ts applies it. */
export type SetupAction =
  | { do: 'bar'; at: BarAt }
  | { do: 'start'; start: string }
  | { do: 'show'; setup: string }
  | { do: 'add'; kind: SetupKind }
  | { do: 'rename'; setup: string; name: string }
  | { do: 'move'; setup: string; to: number }
  | { do: 'remove'; setup: string };

/** The most setups the workspace keeps: its own bound (internal/workspace). */
const MOST = 9;
export const NO_SETUPS: SetupsView = { list: [], current: '', start: 'last', bar: 'top' };

/** A setup moved one place up (-1) or down (1): what the workspace is asked, or nothing past either end. */
export function moveBy(setups: SetupsView, id: string, by: -1 | 1): SetupAction | undefined {
  const at = setups.list.findIndex((setup) => setup.id === id);
  const to = at + by;
  return at >= 0 && to >= 0 && to < setups.list.length ? { do: 'move', setup: id, to } : undefined;
}

/** Whether another setup can be added: fewer than the workspace's bound. */
export const canAdd = (setups: SetupsView) => setups.list.length < MOST;

import type { Tiles } from './tiles.ts';
import type { SetupAction as BarAction } from '../setups.ts';
type SetupKind = 'single' | 'multi';
type Setup = { id: string; name: string; kind: SetupKind; tiles: Tiles };
type BarAt = 'top' | 'bottom';
/** The setups, the one shown, the one shown at start (LAST: the one last shown), and where the bar sits. */
export type Setups = { list: Setup[]; current: string; start: string; bar: BarAt };
export type SetupAction = BarAction | { do: 'step'; by: 1 | -1 };
const SINGLE: Setup = { id: 'w1', name: 'Single', kind: 'single', tiles: { root: null, focus: null } };
export const FIRST_SETUPS: Setups = { list: [SINGLE], current: 'w1', start: 'last', bar: 'top' };
/** The setup shown. */
export function currentSetup(setups: Setups): Setup {
  return setups.list.find((setup) => setup.id === setups.current) ?? setups.list[0] ?? SINGLE;
}

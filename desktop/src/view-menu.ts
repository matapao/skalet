// The View menu of the desktop app's main window (pages.ts): the panes split, closed and walked between; the sidebar
// shown or hidden; the setups switched between (Next and Previous Setup, and each by Cmd/Ctrl and its number), added
// and edited; which shows at start; and where the bar of open apps sits. Then the usual items. It is built anew
// whenever the setups change, so their names and the one shown are its own. Electron's types only, so its tests run
// on plain Node.
import type { MenuItemConstructorOptions } from 'electron';
import { LAST, MAX_SETUPS, type BarAt, type SetupAction, type SetupKind } from './setups.js';
import type { Side, TileAction } from './tiles.js';

/** What the View menu shows of the setups: their names and kinds in order, the one shown, the start, the bar. */
export type SetupsView = {
  list: { id: string; name: string; kind: SetupKind }[];
  current: string;
  start: string;
  bar: BarAt;
};

/** What the View menu asks of the window's pages. */
export type ViewPages = {
  tiles(action: TileAction): void;
  setup(action: SetupAction): void;
  setups(): SetupsView;
  sidebar(): void;
  editSetups(): void;
};

export function viewMenu(pages: () => ViewPages | undefined): MenuItemConstructorOptions {
  const tiles = (action: TileAction) => () => pages()?.tiles(action);
  const setup = (action: SetupAction) => () => pages()?.setup(action);
  const move = (side: Side, label: string, key: string): MenuItemConstructorOptions => ({
    id: 'focus-' + side,
    label,
    accelerator: 'CmdOrCtrl+Alt+' + key,
    click: tiles({ do: 'move', side }),
  });
  const shown = pages()?.setups();
  const setups: MenuItemConstructorOptions[] = (shown?.list ?? []).slice(0, MAX_SETUPS).map((each, index) => ({
    id: 'setup-' + String(index + 1),
    label: each.name,
    type: 'radio',
    checked: each.id === shown?.current,
    accelerator: 'CmdOrCtrl+' + String(index + 1),
    click: setup({ do: 'show', setup: each.id }),
  }));
  const start: MenuItemConstructorOptions[] = [
    {
      id: 'start-last',
      label: 'The Last One Used',
      type: 'radio',
      checked: shown?.start === LAST,
      click: setup({ do: 'start', start: LAST }),
    },
    ...(shown?.list ?? []).map((each): MenuItemConstructorOptions => ({
      id: 'start-' + each.id,
      label: each.name,
      type: 'radio',
      checked: shown?.start === each.id,
      click: setup({ do: 'start', start: each.id }),
    })),
  ];
  const bar = (at: BarAt, label: string): MenuItemConstructorOptions => ({
    id: 'bar-' + at,
    label,
    type: 'radio',
    checked: (shown?.bar ?? 'top') === at,
    click: setup({ do: 'bar', at }),
  });
  return {
    label: 'View',
    submenu: [
      {
        id: 'split-right',
        label: 'Split Right',
        accelerator: 'CmdOrCtrl+D',
        click: tiles({ do: 'split', side: 'right', origin: null }),
      },
      {
        id: 'split-down',
        label: 'Split Down',
        accelerator: 'CmdOrCtrl+Shift+D',
        click: tiles({ do: 'split', side: 'down', origin: null }),
      },
      { id: 'close-pane', label: 'Close Pane', accelerator: 'CmdOrCtrl+Shift+W', click: tiles({ do: 'close' }) },
      { type: 'separator' },
      move('left', 'Focus the Pane on the Left', 'Left'),
      move('right', 'Focus the Pane on the Right', 'Right'),
      move('up', 'Focus the Pane Above', 'Up'),
      move('down', 'Focus the Pane Below', 'Down'),
      { type: 'separator' },
      {
        id: 'sidebar',
        label: 'Show or Hide the Sidebar',
        accelerator: 'CmdOrCtrl+Shift+S',
        click: () => pages()?.sidebar(),
      },
      { type: 'separator' },
      {
        id: 'setup-next',
        label: 'Next Setup',
        accelerator: 'CmdOrCtrl+Shift+]',
        click: setup({ do: 'step', by: 1 }),
      },
      {
        id: 'setup-previous',
        label: 'Previous Setup',
        accelerator: 'CmdOrCtrl+Shift+[',
        click: setup({ do: 'step', by: -1 }),
      },
      ...setups,
      {
        id: 'setup-new-single',
        label: 'New Single Setup',
        enabled: (shown?.list.length ?? MAX_SETUPS) < MAX_SETUPS,
        click: setup({ do: 'add', kind: 'single' }),
      },
      {
        id: 'setup-new-multi',
        label: 'New Multi Setup',
        enabled: (shown?.list.length ?? MAX_SETUPS) < MAX_SETUPS,
        click: setup({ do: 'add', kind: 'multi' }),
      },
      { id: 'setups-edit', label: 'Edit Setups…', click: () => pages()?.editSetups() },
      { id: 'at-start', label: 'At Start', submenu: start },
      { type: 'separator' },
      bar('top', 'Open Apps at the Top'),
      bar('bottom', 'Open Apps at the Bottom'),
      { type: 'separator' },
      { role: 'reload' },
      { role: 'forceReload' },
      { role: 'toggleDevTools' },
      { type: 'separator' },
      { role: 'resetZoom' },
      { role: 'zoomIn' },
      { role: 'zoomOut' },
      { type: 'separator' },
      { role: 'togglefullscreen' },
    ],
  };
}

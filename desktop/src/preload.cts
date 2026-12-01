// The launcher's way to the desktop shell, in the main window only (pages.ts): which app's page shows below its bar,
// or the launcher itself; closing a page; the room its bars and sidebar take, which the pages leave free; what it asks
// of the panes the pages are tiled in (a split, a move, a resize, a place, a tab's menu) and of the window's setups (one
// shown, added, renamed, reordered, removed; the start; where the bar sits), which the shell checks; the pages open,
// where the panes are and the setups, which the shell tells it on every change and again whenever it loads; and another Skalet
// to connect to, by its SSH destination (remote.ts). Nothing else crosses: the shell checks every message, and opening a page stays
// window.open's, as in a browser. A sandboxed preload is a CommonJS script,
// whose require gives Electron's renderer modules only.
{
  const { contextBridge, ipcRenderer } = require('electron') as typeof import('electron');
  const listeners: ((pages: unknown) => void)[] = [];
  let latest: unknown = null;
  ipcRenderer.on('desktop:pages', (_event, pages: unknown) => {
    latest = pages;
    for (const listener of listeners) listener(pages);
  });
  contextBridge.exposeInMainWorld('skaletDesktop', {
    show: (origin: unknown) => ipcRenderer.send('desktop:show', typeof origin === 'string' ? origin : null),
    close: (origin: unknown) => {
      if (typeof origin === 'string') ipcRenderer.send('desktop:close', origin);
    },
    inset: (top: unknown, right: unknown, bottom: unknown) =>
      ipcRenderer.send('desktop:inset', top, right, bottom ?? 0),
    tiles: (action: unknown) => ipcRenderer.send('desktop:tiles', action),
    setups: (action: unknown) => ipcRenderer.send('desktop:setups', action),
    connect: (destination: unknown) => {
      if (typeof destination === 'string') ipcRenderer.send('desktop:connect', destination);
    },
    onPages: (listener: unknown) => {
      if (typeof listener !== 'function') return;
      const told = (pages: unknown) => void Reflect.apply(listener, undefined, [pages]);
      listeners.push(told);
      if (latest !== null) told(latest);
    },
  });
}

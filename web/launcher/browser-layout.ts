import { el } from '../shared/dom.ts';
import { installedApps } from './apps.ts';
import { appFrame } from './app-frame.ts';
import { currentSetup, FIRST_SETUPS, type SetupAction } from './layout/setups.ts';
import { arrange, neighbour, panes, tabMenu, type TileAction, type Rect } from './layout/tiles.ts';
import type { PageList } from './pages.ts';
import type { TilesView } from './tiles.ts';
import type { SetupsView } from './setups.ts';
import { editWorkspace } from './workspace-store.ts';
type Page = { origin: string; url: string; title: string };

type Display = PageList & { tiles: TilesView; setups: SetupsView };

export function browserLayout() {
  let layout = FIRST_SETUPS;
  const pages = new Map<string, Page>();
  const frames = new Map<string, HTMLIFrameElement>();
  let visible = false,
    lifted = false,
    booted = false;
  let top = 0,
    right = 0,
    bottom = 0;
  let callback: ((state: Display) => void) | undefined;
  const compact = matchMedia('(max-width: 680px)');
  const pageNav = el('button', { type: 'button', class: 'page', 'aria-label': 'Next pane' });
  pageNav.hidden = true;
  document.querySelector('.actions')?.prepend(pageNav);
  const valid = (value: unknown) => {
    if (typeof value !== 'string') return undefined;
    const u = URL.parse(value);
    if (
      !u ||
      u.username ||
      u.password ||
      !installedApps().some((a) =>
        a.listeners.some((l) => l.audience === 'owner' && l.url && new URL(l.url).origin === u.origin),
      )
    )
      return undefined;
    return u.origin;
  };
  function remember(address: string) {
    const origin = valid(address);
    if (!origin) return undefined;
    if (!pages.has(origin))
      pages.set(origin, {
        origin,
        url: address,
        title: installedApps().find((a) => a.open && new URL(a.open).origin === origin)?.name ?? origin,
      });
    return origin;
  }
  const room = (): Rect => ({
    x: 0,
    y: top,
    width: Math.max(0, innerWidth - right),
    height: Math.max(0, innerHeight - top - bottom),
  });
  function draw() {
    const here = currentSetup(layout);
    const box = room();
    let placed = arrange(here.tiles.root, box);
    const activity = placed.panes[1]?.id;
    const i = Math.max(
      0,
      placed.panes.findIndex((p) => p.id === here.tiles.focus),
    );
    pageNav.hidden = !compact.matches || !visible || placed.panes.length < 2;
    if (!pageNav.hidden) {
      pageNav.textContent = 'Pane ' + String(i + 1) + ' / ' + placed.panes.length;
      const pane = placed.panes[i];
      if (pane) placed = { panes: [{ ...pane, rect: box }], separators: [] };
    }
    const pinned = new Map(panes(here.tiles.root).map((p) => [p.id, p.place ?? null]));
    const seen = new Set<string>();
    for (const p of placed.panes) {
      const page = p.origin && pages.get(p.origin);
      if (!page || !visible || lifted) continue;
      let f = frames.get(page.origin);
      if (!f) {
        f = appFrame(page.origin, page.url);
        frames.set(page.origin, f);
        document.body.append(f);
      }
      seen.add(page.origin);
      f.dataset.pane = p.id;
      f.hidden = false;
      const rect = p.rect;
      Object.assign(f.style, {
        left: rect.x + 'px',
        top: rect.y + 'px',
        width: rect.width + 'px',
        height: rect.height + 'px',
      });
    }
    for (const [origin, f] of frames) {
      if (!pages.has(origin)) {
        f.remove();
        frames.delete(origin);
      } else f.hidden = !seen.has(origin);
    }
    const shown = visible ? (placed.panes.find((p) => p.id === here.tiles.focus)?.origin ?? null) : null;
    callback?.({
      open: [...pages.values()],
      shown,
      setups: layout,
      tiles: {
        visible,
        lifted,
        focus: here.tiles.focus,
        room: box,
        panes: placed.panes.map((p) => ({ ...p, activity: p.id === activity, place: pinned.get(p.id) ?? null })),
        separators: placed.separators,
      },
    });
  }
  function edit(action: { scope: string; do: string }) {
    editWorkspace(action, (state) => {
      pages.clear();
      for (const url of state.pages) remember(url);
      layout = state.layout;
      visible = state.visible;
      draw();
    });
  }
  function show(url: string | null) {
    if (url !== null && !valid(url)) return;
    const action = url === null ? { scope: 'page', do: 'home' } : { scope: 'page', do: 'open', url };
    edit(action);
  }
  function setups(action: SetupAction) {
    edit({ scope: 'setup', ...action });
  }
  function tiles(action: TileAction) {
    const here = currentSetup(layout),
      t = here.tiles;
    if (action.do === 'lift') {
      lifted = action.on;
      draw();
      return;
    }
    lifted = false;
    switch (action.do) {
      case 'menu': {
        const dialog = el('dialog', { 'aria-label': 'Pane menu' });
        for (const item of tabMenu(t, action.origin, here.kind === 'multi')) {
          const btn = el('button', { type: 'button' }, item.label);
          btn.disabled = !item.enabled;
          btn.addEventListener('click', () => {
            dialog.close();
            tiles(item.action);
          });
          dialog.append(btn);
        }
        const dismiss = el('button', { type: 'button' }, 'Close menu');
        dismiss.onclick = () => dialog.close();
        dialog.append(dismiss);
        dialog.onclose = () => dialog.remove();
        document.body.append(dialog);
        dialog.showModal();
        return;
      }
      case 'move': {
        const pane = neighbour(arrange(t.root, room()), t.focus, action.side);
        if (pane) tiles({ do: 'focus', pane });
        return;
      }
      default:
        edit({ scope: 'tile', ...action });
    }
  }
  pageNav.onclick = () => {
    const t = currentSetup(layout).tiles,
      ps = panes(t.root);
    const p = ps[(ps.findIndex((p) => p.id === t.focus) + 1) % ps.length];
    if (p) tiles({ do: 'focus', pane: p.id });
  };
  document.addEventListener('skalet:apps', () => {
    edit({ scope: 'workspace', do: booted ? 'sync' : 'boot' });
    booted = true;
  });
  document.addEventListener('click', (e) => {
    const a = e.target instanceof Element ? e.target.closest('a[href]') : null;
    if (a instanceof HTMLAnchorElement && valid(a.href)) {
      e.preventDefault();
      show(a.href);
    }
  });
  document.addEventListener('skalet:open-app', (e) => {
    if (e instanceof CustomEvent && typeof e.detail === 'string') show(e.detail);
  });
  document.addEventListener('keydown', (e) => {
    if (!(e.metaKey || e.ctrlKey)) return;
    if (e.shiftKey && e.code === 'KeyH') {
      e.preventDefault();
      show(null);
    } else if (e.shiftKey && ['BracketLeft', 'BracketRight'].includes(e.code)) {
      e.preventDefault();
      setups({ do: 'step', by: e.code === 'BracketLeft' ? -1 : 1 });
    } else if (!e.shiftKey && /^[1-9]$/.test(e.key)) {
      const target = layout.list[Number(e.key) - 1];
      if (target) {
        e.preventDefault();
        setups({ do: 'show', setup: target.id });
      }
    }
  });
  let swipe = 0,
    previous = 0;
  document.addEventListener(
    'wheel',
    (event) => {
      if (!visible || event.ctrlKey || Math.abs(event.deltaX) <= Math.abs(event.deltaY) * 2) return;
      if (event.timeStamp - previous > 250) swipe = 0;
      previous = event.timeStamp;
      swipe += event.deltaX;
      if (Math.abs(swipe) > 100) {
        setups({ do: 'step', by: swipe > 0 ? 1 : -1 });
        swipe = 0;
        previous = event.timeStamp + 450;
      }
    },
    { passive: true },
  );
  window.addEventListener('blur', () => {
    requestAnimationFrame(() => {
      const f = document.activeElement;
      if (f instanceof HTMLIFrameElement && f.dataset.pane && f.dataset.pane !== currentSetup(layout).tiles.focus)
        tiles({ do: 'focus', pane: f.dataset.pane });
    });
  });
  window.addEventListener('resize', draw);
  compact.addEventListener('change', draw);
  return {
    show,
    tiles,
    setups,
    onPages(fn: (s: Display) => void) {
      callback = fn;
      draw();
    },
    close(origin: string) {
      const action = { scope: 'page', do: 'close', origin };
      edit(action);
    },
    inset(t: number, r: number, b = 0) {
      if (t === top && r === right && b === bottom) return;
      top = t;
      right = r;
      bottom = b;
      draw();
    },
  };
}

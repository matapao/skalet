// Where an app's page shows in the main window (pages.ts): below the launcher's bar, left of its sidebar, and above
// the bar of open apps when that sits at the bottom, the room the launcher says they take, in its CSS pixels. No
// Electron import, so its tests run on plain Node.

export type Size = { width: number; height: number };
/** The room the launcher's bar (top), sidebar (right) and the bar of open apps at the bottom (bottom) take, in the
 *  launcher's CSS pixels. */
export type Inset = { top: number; right: number; bottom: number };
export type Rectangle = { x: number; y: number; width: number; height: number };

/** More room than any screen has: an inset is never taken as larger. */
const MOST = 100_000;

/** The room the launcher says its bars and sidebar take, if it says it in finite, non-negative numbers. A launcher
 *  from before the bar could sit at the bottom says no bottom, which is none. */
export function readInset(top: unknown, right: unknown, bottom: unknown = 0): Inset | undefined {
  const fine = (value: unknown): value is number => typeof value === 'number' && Number.isFinite(value) && value >= 0;
  if (!fine(top) || !fine(right) || !fine(bottom)) return undefined;
  return { top: Math.min(top, MOST), right: Math.min(right, MOST), bottom: Math.min(bottom, MOST) };
}

/** Whole pixels from 0 to most, rounded up, so the page never covers the edge of the bar or the sidebar. */
function pixels(value: number, most: number) {
  return Number.isFinite(value) ? Math.min(most, Math.max(0, Math.ceil(value))) : 0;
}

/** Where a page shows in a window's content of this size (Electron's pixels, which the launcher's CSS pixels are at
 *  its zoom factor): the content below the bar, left of the sidebar and above the bar at the bottom, in whole pixels,
 *  never outside the window. */
export function frame(content: Size, inset: Inset, zoom: number): Rectangle {
  const width = pixels(content.width, MOST);
  const height = pixels(content.height, MOST);
  const scale = Number.isFinite(zoom) && zoom > 0 ? zoom : 1;
  const top = pixels(inset.top * scale, height);
  const right = pixels(inset.right * scale, width);
  const bottom = pixels(inset.bottom * scale, height - top);
  return { x: 0, y: top, width: width - right, height: height - top - bottom };
}

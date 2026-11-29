// Where an app's page shows in the main window (pages.ts): below the launcher's bar and left of its sidebar, the room
// the launcher says they take, in its CSS pixels. No Electron import, so its tests run on plain Node.

export type Size = { width: number; height: number };
/** The room the launcher's bar (top) and sidebar (right) take, in the launcher's CSS pixels. */
export type Inset = { top: number; right: number };
export type Rectangle = { x: number; y: number; width: number; height: number };

/** More room than any screen has: an inset is never taken as larger. */
const MOST = 100_000;

/** The room the launcher says its bar and sidebar take, if it says it in finite, non-negative numbers. */
export function readInset(top: unknown, right: unknown): Inset | undefined {
  const fine = (value: unknown): value is number => typeof value === 'number' && Number.isFinite(value) && value >= 0;
  return fine(top) && fine(right) ? { top: Math.min(top, MOST), right: Math.min(right, MOST) } : undefined;
}

/** Whole pixels from 0 to most, rounded up, so the page never covers the edge of the bar or the sidebar. */
function pixels(value: number, most: number) {
  return Number.isFinite(value) ? Math.min(most, Math.max(0, Math.ceil(value))) : 0;
}

/** Where a page shows in a window's content of this size (Electron's pixels, which the launcher's CSS pixels are at
 *  its zoom factor): the content below the bar and left of the sidebar, in whole pixels, never outside the window. */
export function frame(content: Size, inset: Inset, zoom: number): Rectangle {
  const width = pixels(content.width, MOST);
  const height = pixels(content.height, MOST);
  const scale = Number.isFinite(zoom) && zoom > 0 ? zoom : 1;
  const top = pixels(inset.top * scale, height);
  const right = pixels(inset.right * scale, width);
  return { x: 0, y: top, width: width - right, height: height - top };
}

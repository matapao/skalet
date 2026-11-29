// MCP Apps' frames in the host's window: an iframe the host makes for an app (data-app-frame, its id; data-app-resource,
// the app's ui:// address), and the event that says frames are about to go with what holds them, so that the display
// bridge asks each app in them to tear down first (mcp-app-bridge.ts).

/** The attribute that marks an app's frame, and names it for the host. */
export const APP_FRAME = 'data-app-frame';
/** The attribute that holds the app's ui:// address. */
export const APP_RESOURCE = 'data-app-resource';

/** Frames about to go with what holds them: an event from the element whose contents go, just before they do. The
 *  frames go at once after, so an app may not hear it. Sent only where there is an app's frame. */
export const FRAMES_LEAVING = 'ui-frames-leaving';
export function framesLeaving(from: Element): void {
  if (from.querySelector(`iframe[${APP_FRAME}]`)) from.dispatchEvent(new Event(FRAMES_LEAVING, { bubbles: true }));
}

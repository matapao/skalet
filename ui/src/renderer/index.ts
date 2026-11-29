// @skalet/ui/renderer: the window's side of the protocols, in a browser (an Electron window, a web app). A2UI surfaces
// drawn by A2UI's own Lit renderer (mountSurface), and the display bridge of MCP Apps in the frames the host makes for
// them (connectAppFrames). The look, the layout and every element around them are the host's.
export { mountSurface, BASIC_CATALOG, type MountOptions, type MountedSurfaces } from './surface.js';
export { connectAppFrames, type AppFrameMessage, type AppFramesOptions } from './mcp-app-bridge.js';
export { APP_FRAME, APP_RESOURCE, FRAMES_LEAVING, framesLeaving } from './frames.js';
export { guardA2uiArrays } from './a2ui-limits.js'; // for a host that checks with A2UI's schemas before it mounts a surface
export { html, css, nothing } from 'lit'; // the Lit a host's own catalog components render with: A2UI's, so there is one

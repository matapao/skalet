---
name: skalet-ui
description: Use when building browser pages, communicating with app frames or showing temporary views in the workspace.
---

# Browser interfaces

Serve HTML and CSS from the app's folder. Use browser JavaScript for DOM interactions, iframe messages, browser storage and live events. Skalet serves the browser client at `/.skalet/host/browser.js` on the app's owner listeners, and its Spaces clients at `/.skalet/spaces.js` and `/.skalet/net.js`. Each app listener has its own origin.

The sidebar can publish temporary views using the `show_view` tool. Declare a title and one to four panes. Skalet serves their HTML inside isolated frames. A pane can use its offline worker to update its content. Owner operations and approvals stay in the host.

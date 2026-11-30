// The page that finishes Skalet's install (finish.ts's views), as a data: address: one section for each state, shown
// by the body's data-state. It runs no script of its own (its policy allows none): its preload (finish.cts) shows each
// view it is sent, and sends the person's answer, [Install] or Not now, back to the shell. The launcher's colours
// (web/shared/base.css), light and dark. No Electron import.

/** The page's policy: nothing loads, nothing runs; its own style only. */
export const FINISH_POLICY = "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'";

/** The buttons, by id, and the answer each sends. */
export const FINISH_BUTTONS = {
  install: 'install',
  retry: 'install',
  'not-now': 'not-now',
  'failed-not-now': 'not-now',
};

const STYLE = `
:root { color-scheme: light dark; --paper: #f7f8f6; --ink: #1d2320; --muted: #5d6762; --accent: #2f6f5e;
  --line: #d9ddd9; font: 14px/1.5 -apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif; }
@media (prefers-color-scheme: dark) { :root { --paper: #151918; --ink: #e6ebe8; --muted: #9aa5a0;
  --accent: #7cc4ad; --line: #2c3431; } }
body { margin: 0; background: var(--paper); color: var(--ink); }
main { padding: 32px 36px; max-width: 520px; }
h1 { font-size: 20px; font-weight: 600; margin: 0 0 12px; }
p { margin: 0 0 12px; }
section { display: none; }
body[data-state="ask"] [data-state="ask"], body[data-state="waiting"] [data-state="waiting"],
body[data-state="progress"] [data-state="progress"], body[data-state="failed"] [data-state="failed"] { display: block; }
.actions { display: flex; gap: 12px; align-items: center; margin: 20px 0 8px; }
button { font: inherit; padding: 6px 16px; border-radius: 6px; border: 1px solid var(--line);
  background: transparent; color: var(--ink); cursor: pointer; }
button.primary { background: var(--accent); border-color: var(--accent); color: var(--paper); font-weight: 600; }
button:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.later { color: var(--muted); font-size: 13px; }
ol { list-style: none; padding: 0; margin: 8px 0; }
li { padding: 4px 0; color: var(--muted); }
li[data-done="true"] { color: var(--ink); }
li::before { content: "○"; display: inline-block; width: 1.5em; }
li[data-done="true"]::before { content: "✓"; color: var(--accent); }
details { color: var(--muted); font-size: 13px; }
details p { white-space: pre-wrap; overflow-wrap: anywhere; }
`;

const BODY = `<main>
<h1 id="title"></h1>
<section data-state="ask">
  <p id="text"></p>
  <div class="actions">
    <button id="install" class="primary" type="button">Install</button>
    <button id="not-now" type="button">Not now</button>
  </div>
  <p class="later" id="later"></p>
</section>
<section data-state="waiting">
  <p id="waiting"></p>
</section>
<section data-state="progress">
  <ol id="steps"></ol>
</section>
<section data-state="failed">
  <p id="reason"></p>
  <details id="details"><summary>Details</summary><p id="detail"></p></details>
  <div class="actions">
    <button id="retry" class="primary" type="button">Try again</button>
    <button id="failed-not-now" type="button">Not now</button>
  </div>
</section>
</main>`;

/** The page, whole. */
export function finishPage(): string {
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="${FINISH_POLICY}">
<title>Skalet</title>
<style>${STYLE}</style>
</head>
<body>
${BODY}
</body>
</html>
`;
}

/** The page as the window loads it. */
export function finishAddress(): string {
  return 'data:text/html;charset=utf-8,' + encodeURIComponent(finishPage());
}

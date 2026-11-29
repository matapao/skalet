// Text in a surface is drawn as it is, never as Markdown. A2UI's Text reads Markdown through a renderer it asks its
// ancestors for (Lit's context protocol), before any renderer set for the whole page (setMarkdownRenderer): every
// surface the UI draws answers with one that escapes the text, so a tool's text never becomes markup, and a renderer a
// host set for its own A2UI never reaches the UI's surfaces. The UI's own Markdown is parsed on the server (documents).

/** The key A2UI's Text asks for its Markdown renderer by. */
const MARKDOWN = Symbol.for('A2UIMarkdown');
const ESCAPES: Record<string, string> = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
/** Text as HTML that says it as it is. */
const escaped = (text: string) => text.replace(/[&<>"']/g, (c) => ESCAPES[c]);
/** The renderer every surface answers with: the text, escaped (A2UI gives it the text a Text resolved to). */
const plain = (text: unknown) => Promise.resolve(escaped(typeof text === 'string' ? text : ''));

type ContextRequest = Event & { context?: unknown; callback?: (value: unknown, unsubscribe?: () => void) => void };

/** An element whose surfaces draw their text as it is: it answers each Text's request for a Markdown renderer. */
export function drawTextAsItIs(element: HTMLElement): void {
  element.addEventListener('context-request', (event: Event) => {
    const request = event as ContextRequest;
    if (request.context !== MARKDOWN || typeof request.callback !== 'function') return;
    event.stopPropagation();
    request.callback(plain, () => {}); // it never changes, so there is nothing to unsubscribe from
  });
}

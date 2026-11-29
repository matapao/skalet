// Small DOM helpers: elements made with their text as text, never as HTML.

type Child = Node | string | null | undefined | false;

export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  props: Partial<Record<string, string>> = {},
  ...children: Child[]
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  for (const [name, value] of Object.entries(props)) if (value !== undefined) node.setAttribute(name, value);
  for (const child of children) if (child) node.append(child);
  return node;
}

export function byId(id: string): HTMLElement {
  const node = document.getElementById(id);
  if (!node) throw new Error('The page has no #' + id + '.');
  return node;
}

/** Says what went wrong where the page shows its status. */
export function showError(error: unknown) {
  const status = document.getElementById('status');
  const message = error instanceof Error ? error.message : String(error);
  if (status) status.textContent = message;
  else console.error(message);
}

export function dialogById(id: string): HTMLDialogElement {
  const node = byId(id);
  if (!(node instanceof HTMLDialogElement)) throw new Error('#' + id + ' is not a dialog.');
  return node;
}

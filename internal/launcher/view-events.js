// Forward only local controls to this pane's worker. The rendered document has no access to launcher capabilities.
for (const kind of ['click', 'input', 'change', 'submit']) {
  document.addEventListener(kind, (event) => {
    if (kind === 'submit') event.preventDefault();
    if (!(event.target instanceof Element)) return;
    const element = event.target.closest('[data-action],[name],button,a');
    if (!element) return;
    if (element.closest('a')) event.preventDefault();
    const action = element.dataset.action || element.getAttribute('name') || element.id;
    if (action)
      parent.postMessage({ type: kind, action, value: element.value ?? '', checked: element.checked ?? false }, '*');
  });
}

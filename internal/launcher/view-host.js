const frame = document.querySelector('iframe');
let worker,
  started = false;
const maxHTML = 262144;
const projection = document.querySelector('#events').textContent;

function display(markup, run = false) {
  const template = document.createElement('template');
  template.innerHTML = markup;
  const code = [];
  for (const element of template.content.querySelectorAll('script,iframe,frame,object,embed,link,meta,base,portal')) {
    if (
      run &&
      element.localName === 'script' &&
      !element.hasAttribute('src') &&
      ['', 'text/javascript', 'application/javascript', 'module'].includes(element.type || '')
    )
      code.push(element.textContent);
    element.remove();
  }
  const page =
    '<!doctype html><meta charset=utf-8><meta name=viewport content="width=device-width, initial-scale=1">' +
    template.innerHTML +
    '<script>' +
    projection +
    '</' +
    'script>';
  frame.src = 'data:text/html;charset=utf-8,' + encodeURIComponent(page);
  if (code.length) {
    const prelude = 'const render = html => self.postMessage({html:String(html)});\n';
    const workerScript = prelude + code.join('\n');
    worker = new Worker('data:text/javascript;charset=utf-8,' + encodeURIComponent(workerScript));
    worker.onmessage = (event) => {
      const html = event.data?.html;
      if (typeof html === 'string' && html.length <= maxHTML) display(html);
    };
    worker.onerror = (event) => {
      document.querySelector('output').textContent = event.message || 'This view’s script could not run.';
    };
  }
}
addEventListener('message', (event) => {
  if (event.source === parent && !started && typeof event.data === 'string' && event.data.length <= maxHTML) {
    started = true;
    display(event.data, true);
  } else if (
    worker &&
    event.source === frame.contentWindow &&
    event.data?.action &&
    typeof event.data.action === 'string'
  ) {
    worker.postMessage(event.data);
  }
});
addEventListener('pagehide', () => {
  worker?.terminate();
});

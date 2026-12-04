// The installed window can explain a disconnected workspace. Owner API responses, app content and credentials
// always go straight to the service. Only a navigation to the launcher gets this offline response.
self.addEventListener('fetch', (event) => {
  const request = event.request;
  const url = new URL(request.url);
  if (
    request.mode !== 'navigate' ||
    request.method !== 'GET' ||
    url.origin !== self.location.origin ||
    url.pathname !== '/'
  )
    return;
  event.respondWith(
    fetch(request).catch(
      () =>
        new Response(
          '<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Skalet</title><main><h1>Workspace offline</h1><p>Start Skalet on this computer or reconnect your remote workspace over SSH.</p><a href="/">Try again</a></main></html>',
          {
            status: 503,
            headers: {
              'Content-Type': 'text/html; charset=utf-8',
              'Cache-Control': 'no-store',
              'Content-Security-Policy': "default-src 'none'; base-uri 'none'; frame-ancestors 'none'",
            },
          },
        ),
    ),
  );
});

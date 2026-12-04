const values = new URLSearchParams(location.hash.slice(1));
history.replaceState(null, '', location.pathname);
// Another listener of the app the launcher opens takes its ticket here and stays: it tells the launcher, which waits,
// whether or not it took it. The message carries nothing: the launcher knows the frame by its window and origin.
const tell = values.get('tell') === '1';
(async () => {
  const path = values.get('path') || '/';
  const url = new URL(path, location.origin);
  if (url.origin !== location.origin || !path.startsWith('/')) throw new Error();
  const res = await fetch('/.skalet/open', {
    method: 'POST',
    redirect: 'error',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({ ticket: values.get('ticket') || '' }),
  });
  if (!res.ok) throw new Error();
  // The secret this frame's pages send with what they ask of Skalet: kept in this origin, for this tab, alone.
  sessionStorage.setItem('skalet-frame', (await res.json()).page);
  if (tell) parent.postMessage('skalet-listener', '*');
  else location.replace(url);
})().catch(() => {
  if (tell) parent.postMessage('skalet-listener', '*');
  document.body.textContent = 'This app could not open. Reopen it from the App menu.';
});

type InstallPrompt = Event & { prompt(): Promise<unknown> };
let available: InstallPrompt | undefined;
let installed = false;
let redraw: (() => void) | undefined;
window.addEventListener('beforeinstallprompt', (event) => {
  event.preventDefault();
  available = event as InstallPrompt;
  redraw?.();
});
window.addEventListener('appinstalled', () => {
  installed = true;
  available = undefined;
  redraw?.();
});

export function installWorkspace(section: HTMLElement) {
  section.querySelector('a')!.textContent = location.origin + '/';
  const button = section.querySelector('button')!;
  redraw = () => {
    const standalone = installed || matchMedia('(display-mode: standalone)').matches;
    section.querySelector<HTMLElement>('[data-installed]')!.hidden = !standalone;
    section.querySelector<HTMLElement>('[data-install-help]')!.hidden = standalone;
    button.hidden = standalone || !available;
  };
  button.onclick = () => {
    const offer = available;
    available = undefined;
    redraw?.();
    if (offer) void offer.prompt().catch(() => undefined);
  };
  redraw();
}

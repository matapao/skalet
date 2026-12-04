import { ownerFetch } from '../shared/browser.ts';
import { readAnswer } from '../shared/api.ts';

export async function fragment(path: string) {
  const response = await ownerFetch(path, { headers: { Accept: 'text/vnd.skalet.fragment+html' } });
  const text = await response.text();
  if (!response.ok) readAnswer(response.status, text);
  if (response.status !== 204 && response.headers.get('Content-Type') !== 'text/html; charset=utf-8')
    throw new Error('Skalet could not load this panel.');
  const template = document.createElement('template');
  template.innerHTML = text;
  return { content: template.content, headers: response.headers };
}

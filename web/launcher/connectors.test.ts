import test from '../testing/runner.ts';
import assert from '../testing/assert.ts';
import { clientValues, inputValues, readDescription, showKind } from './connectors.ts';

function formOf(html: string) {
  const form = document.createElement('form');
  form.innerHTML = html;
  return form;
}

test("an api connector's inputs send a secret only when typed, and forget it once sent", () => {
  const form = formOf(
    '<input name="company" value="  acme "><input name="note" value=""><input name="api_key" type="password" data-secret>' +
      '<input name="client_secret" type="password" data-secret>',
  );
  const key = form.querySelector<HTMLInputElement>('[name=api_key]')!;
  key.value = 'typed-secret';
  assert.deepEqual(inputValues(form), { company: 'acme', note: '', api_key: 'typed-secret' });
  assert.equal(key.value, '');
  assert.deepEqual(inputValues(form), { company: 'acme', note: '' });
});

test('a description is JSON within its bound', () => {
  assert.deepEqual(readDescription('{"name":"Books"}'), { name: 'Books' });
  assert.throws(() => readDescription('name: Books'), /not JSON/);
  assert.throws(() => readDescription(JSON.stringify({ pad: 'x'.repeat(256 * 1024) })), /256 KiB/);
});

test("the add form shows an endpoint's fields or a description's, and sends only those shown", () => {
  const form = formOf(
    '<label data-kind="endpoint"><input name="url" required></label><label data-kind="api" hidden><textarea name="api" disabled></textarea></label>',
  );
  showKind(form, 'api');
  const [endpoint, api] = form.querySelectorAll<HTMLElement>('[data-kind]');
  assert.ok(endpoint.hidden && form.querySelector<HTMLInputElement>('[name=url]')!.disabled);
  assert.ok(!api.hidden && !form.querySelector('textarea')!.disabled);
  showKind(form, 'http');
  assert.ok(!endpoint.hidden && api.hidden && form.querySelector('textarea')!.disabled);
});

test("an MCP connection's own client sends its secret only when typed, and forgets it once sent", () => {
  const form = formOf(
    '<input name="clientId" value=" own-id "><input name="clientSecret" type="password" data-secret>' +
      '<select name="redirectHost"><option value="127.0.0.1">127.0.0.1</option><option value="localhost" selected>localhost</option></select>',
  );
  const secret = form.querySelector<HTMLInputElement>('[name=clientSecret]')!;
  secret.value = 'own-secret';
  assert.deepEqual(clientValues(form), { clientId: 'own-id', redirectHost: 'localhost', clientSecret: 'own-secret' });
  assert.equal(secret.value, '');
  assert.deepEqual(clientValues(form), { clientId: 'own-id', redirectHost: 'localhost' });
});

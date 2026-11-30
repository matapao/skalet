// A Skalet on another computer, as the shell connects to it (remote.ts), with a stand-in for ssh on plain Node
// (fake-ssh.ts): the destination taken only as SSH's own (fast-check), the launcher's address and the owner's token
// asked, the SOCKS proxy held open until stop(), and a refusal, an answer that isn't an address and a connection that
// drops, each said.
import assert from 'node:assert/strict';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { connect } from 'node:net';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { after, test } from 'node:test';
import { pathToFileURL } from 'node:url';
import fc from 'fast-check';
import { connectCore, sshDestination, sshTarget } from '../src/remote.js';

const dir = mkdtempSync(path.join(tmpdir(), 'skalet-desktop-ssh-'));
after(() => rmSync(dir, { recursive: true, force: true }));
/** The stand-in as a program of its own, as ssh is: a #! line for this Node, which runs fake-ssh.js. */
const SSH = path.join(dir, 'ssh');
const MODULE = pathToFileURL(path.join(import.meta.dirname, 'fake-ssh.js')).href;
writeFileSync(SSH, `#!${process.execPath}\nimport(${JSON.stringify(MODULE)});\n`, { mode: 0o755 });

const answers = (port: number) =>
  new Promise<boolean>((resolve) => {
    const socket = connect(port, '127.0.0.1');
    socket.once('connect', () => {
      socket.destroy();
      resolve(true);
    });
    socket.once('error', () => resolve(false));
  });

test('a destination is a host, maybe with its user, and never anything ssh would take as an option', () => {
  for (const ok of ['box', 'pi@raspberrypi.local', 'first.last@10.0.0.5', 'a-b_c@host-1.example', 'me@[fe80::1]'])
    assert.equal(sshDestination(ok), ok, ok);
  for (const refused of ['box:0', 'box:65536', 'box:', 'box:22:22', 'fe80::1'])
    assert.equal(sshDestination(refused), undefined, refused);
  assert.deepEqual(sshTarget('pi@box:443'), ['-p', '443', '--', 'pi@box']);
  assert.deepEqual(sshTarget('[fe80::1]:2222'), ['-p', '2222', '--', '[fe80::1]']);
  assert.deepEqual(sshTarget('pi@box'), ['--', 'pi@box']);
  for (const refused of [
    '',
    '-oProxyCommand=touch x',
    'a b',
    'user@',
    '@host',
    'host;id',
    'host\n',
    'x'.repeat(300),
    4,
  ])
    assert.equal(sshDestination(refused), undefined, String(refused));
  fc.assert(
    fc.property(fc.string(), (value) => {
      const taken = sshDestination(value);
      if (taken !== undefined) assert.ok(!taken.startsWith('-') && !/\s/.test(taken), taken);
    }),
  );
});

test("it asks the other computer its launcher's address, and holds a proxy open there until stop()", async () => {
  let ended = 0;
  const ran = path.join(dir, 'args.jsonl');
  const core = await connectCore({
    destination: 'pi@box:443',
    ssh: SSH,
    env: { ...process.env, FAKE_SKALET_ADDRESS: 'http://127.0.0.1:4100', FAKE_SSH_ARGS: ran },
    onExit: () => ended++,
  });
  assert.equal(core.launcher, 'http://127.0.0.1:4100');
  assert.equal(core.owned, false, "another computer's Skalet is left running");
  const port = Number(core.proxy?.match(/^socks5:\/\/127\.0\.0\.1:(\d+)$/)?.[1]);
  assert.ok(port > 0, core.proxy);
  assert.equal(await answers(port), true, 'the proxy listens');
  const runs = readFileSync(ran, 'utf8')
    .trim()
    .split('\n')
    .map((line) => JSON.parse(line) as string[]);
  assert.equal(runs.length, 3, "asked its address and its owner's token, then connected");
  assert.equal(core.ownerToken, undefined, "an account there with no owner's token gives none");
  for (const run of runs)
    assert.deepEqual(run.slice(run.indexOf('-p'), run.indexOf('-p') + 4), ['-p', '443', '--', 'pi@box']);
  await core.stop();
  assert.equal(await answers(port), false, 'stop() ends it');
  assert.equal(ended, 0, 'stopped, not ended by itself');
});

test("the owner's token comes over the same SSH, and only as a token", async () => {
  const token = 'Abc-_0123456789abcdefghijklmnopqrstuvwxyzABC';
  const connect = (FAKE_OWNER_TOKEN: string) =>
    connectCore({
      destination: 'pi@box',
      ssh: SSH,
      env: { ...process.env, FAKE_SKALET_ADDRESS: 'http://127.0.0.1:4100', FAKE_OWNER_TOKEN },
    });
  const core = await connect(token);
  assert.equal(core.ownerToken, token);
  await core.stop();
  for (const bad of ['', 'two words', 'x'.repeat(200), 'line\nbreak']) {
    const other = await connect(bad);
    assert.equal(other.ownerToken, undefined, JSON.stringify(bad));
    await other.stop();
  }
});

test("a refusal, an answer that isn't a launcher's address, and a connection that drops are each said", async () => {
  await assert.rejects(
    connectCore({ destination: 'pi@box', ssh: SSH, env: { ...process.env, FAKE_SSH_REFUSE: '1' } }),
    /^Error: pi@box didn't answer: pi@box: Permission denied \(publickey\)\.$/,
  );
  await assert.rejects(
    connectCore({ destination: 'pi@box', ssh: SSH, env: { ...process.env, FAKE_SSH_UNREACHED: '1' } }),
    /didn't answer: ssh: connect to host pi@box port 22: Operation timed out\. If this network keeps its devices apart/,
  );
  await assert.rejects(
    connectCore({ destination: 'pi@box', ssh: SSH, env: { ...process.env, FAKE_SKALET_ADDRESS: 'skalet: no' } }),
    /answered with no launcher's address: skalet: no/,
  );
  const dropped = new Promise<void>((resolve) => {
    void connectCore({
      destination: 'pi@box',
      ssh: SSH,
      env: { ...process.env, FAKE_SKALET_ADDRESS: 'http://127.0.0.1:4100', FAKE_SSH_END_MS: '100' },
      onExit: () => resolve(),
    });
  });
  await dropped;
});

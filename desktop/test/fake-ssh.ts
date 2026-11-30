// A stand-in for ssh in the tests of a Skalet on another computer (remote.test.ts, remote.ts), on plain Node. Asked
// `<destination> skalet address`, it answers FAKE_SKALET_ADDRESS, or refuses as ssh does without a key
// (FAKE_SSH_REFUSE=1), or as one that doesn't reach it
// (FAKE_SSH_UNREACHED=1); asked `skalet owner-token`, it answers FAKE_OWNER_TOKEN, or fails as an account without
// one does; FAKE_SSH_ARGS notes how it was run. Asked for `-D 127.0.0.1:<port>`, it serves SOCKS5 there, as ssh does, connecting on this
// computer (the "other" computer of the tests), and notes each connection in FAKE_SOCKS_LOG; FAKE_SSH_END_MS ends it
// that long after it listens, as a connection that drops. It notes its pid in FAKE_SSH_PID.
import { appendFileSync } from 'node:fs';
import { connect, createServer, type Socket } from 'node:net';

const args = process.argv.slice(2);
const destination = args[args.indexOf('--') + 1];
const rest = args.slice(args.indexOf('--') + 2);

if (process.env.FAKE_SSH_ARGS) appendFileSync(process.env.FAKE_SSH_ARGS, JSON.stringify(args) + '\n');
if (rest.join(' ') === 'skalet address') {
  if (process.env.FAKE_SSH_UNREACHED === '1') {
    console.error(`ssh: connect to host ${destination} port 22: Operation timed out`);
    process.exit(255);
  }
  if (process.env.FAKE_SSH_REFUSE === '1') {
    console.error(`${destination}: Permission denied (publickey).`);
    process.exit(255);
  }
  console.log(process.env.FAKE_SKALET_ADDRESS ?? '');
  process.exit(0);
}
if (rest.join(' ') === 'skalet owner-token') {
  if (process.env.FAKE_OWNER_TOKEN === undefined) {
    console.error("skalet: this account holds no owner's token");
    process.exit(1);
  }
  console.log(process.env.FAKE_OWNER_TOKEN);
  process.exit(0);
}

const at = args[args.indexOf('-D') + 1] ?? '';
const port = Number(at.split(':').at(-1));

/** SOCKS5 with no authentication and CONNECT only, as a browser asks it. */
function socks(client: Socket) {
  client.once('data', (hello: Buffer) => {
    if (hello[0] !== 5) {
      client.destroy();
      return;
    }
    client.write(Buffer.from([5, 0]));
    client.once('data', (request: Buffer) => {
      const type = request[3];
      let host = '';
      let next = 4;
      if (type === 1) {
        host = [...request.subarray(4, 8)].join('.');
        next = 8;
      } else if (type === 3) {
        const length = request[4] ?? 0;
        host = request.subarray(5, 5 + length).toString();
        next = 5 + length;
      } else {
        client.destroy();
        return;
      }
      const target = request.readUInt16BE(next);
      if (process.env.FAKE_SOCKS_LOG) appendFileSync(process.env.FAKE_SOCKS_LOG, `${host}:${target}\n`);
      const upstream = connect(target, host, () => {
        client.write(Buffer.from([5, 0, 0, 1, 0, 0, 0, 0, 0, 0]));
        client.pipe(upstream).pipe(client);
      });
      upstream.on('error', () => client.destroy());
      client.on('error', () => upstream.destroy());
    });
  });
}

if (process.env.FAKE_SSH_PID) appendFileSync(process.env.FAKE_SSH_PID, `${process.pid}\n`);
const server = createServer(socks);
server.listen(port, '127.0.0.1', () => {
  const end = Number(process.env.FAKE_SSH_END_MS);
  if (end > 0) setTimeout(() => process.exit(255), end);
});
process.on('SIGTERM', () => process.exit(0));

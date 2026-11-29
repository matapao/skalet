// A stand-in for the skalet binary in the core's tests (core.test.ts), on plain Node. Started as `skalet serve`, it does
// what FAKE_SKALET names: it prints a start-up line, an existing Skalet's line, nothing, a launcher off loopback, a line
// the schema refuses, or an error. It records in FAKE_RECORD how it was started, and whether and how it was stopped:
// by SIGTERM, or by its stdin closing, as SKALET_EXIT_WITH_STDIN has Skalet do.
import { appendFileSync } from 'node:fs';

const LAUNCHER = 'http://127.0.0.1:41234';
const behaviour = process.env.FAKE_SKALET;
const record = (fields: object) => appendFileSync(String(process.env.FAKE_RECORD), JSON.stringify(fields) + '\n');
const say = (line: object) => console.log(JSON.stringify(line));

record({
  args: process.argv.slice(2),
  pid: process.pid,
  exitWithStdin: process.env.SKALET_EXIT_WITH_STDIN,
  node: process.env.SKALET_NODE,
  nodeElectron: process.env.SKALET_NODE_ELECTRON,
});

/** Runs until it is stopped, as `skalet serve` does: by SIGTERM (unless it is stubborn), or as its stdin closes. It
 *  listens before it says anything, so the shell can stop it as soon as it reads the start-up line. */
function serve() {
  process.on('SIGTERM', () => {
    if (behaviour === 'stubborn') return;
    record({ stopped: 'SIGTERM' });
    process.exit(0);
  });
  process.stdin.on('end', () => {
    record({ stopped: 'stdin' });
    process.exit(0);
  });
  process.stdin.resume();
}

const started = { skalet: '0.1.0', launcher: LAUNCHER, door: null, pid: process.pid, data: '/tmp/skalet-data' };
switch (behaviour) {
  case 'started':
    serve();
    console.log('a line before the start-up line');
    say(started);
    console.log('a line after it');
    break;
  case 'stubborn':
    serve();
    say(started);
    break;
  case 'crashing':
    serve();
    say(started);
    setTimeout(() => process.exit(3), 100);
    break;
  case 'existing':
    // The line of the Skalet that owns the data folder; then it exits, as `skalet serve` does.
    say({ existing: true, skalet: '0.1.0', launcher: LAUNCHER, pid: 4242 });
    break;
  case 'silent':
    serve();
    break;
  case 'elsewhere':
    serve();
    say({ ...started, launcher: 'http://192.168.1.20:4100' });
    break;
  case 'unlike':
    serve();
    say({ skalet: '0.1.0', launcher: LAUNCHER });
    break;
  case 'refused':
    console.error('skalet: this data folder is owned by process 99');
    process.exitCode = 1;
    break;
  default:
    throw new Error(`No such behaviour: ${behaviour}`);
}

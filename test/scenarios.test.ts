// The contract scenarios, test/scenarios/*.json, through the Spaces SDK in Node: against the real binary, built from
// this checkout and started in a temporary folder with examples/shared-notes installed ("sdk"), and against the SDK's
// local space ("solo"). internal/spaces/scenarios_test.go runs the same files against the kernel ("go"), over the
// WebSocket on both subprotocols, the MCP door and the local socket. The two must agree.
//
// A scenario is { about, runners, space, steps }. space: { rules: "shared-state-v1" | null, binary, participants,
// observers, config }. Members are named by short keys ("a", "b"); steps run in order, each naming its member:
//
//   { "join": "a", "name": "Kari", "role": "observer", "lane": "json" | "bin" | "mcp" }   role participant, lane json
//       by default; "mcp" is an agent through the MCP door (Go only). "rules": "x-v1" expects those rules; "invite"
//       says another invite than the link's; "refused": "full" expects the hello refused with that word.
//   { "act": "a", "action": … }                     to the rules
//   { "send": "a", "to": "all" | "leader" | 2, "channel": 3, "data": …, "times": 61 }    JSON messages
//   { "binary": "a", "to": …, "channel": 16, "data": "text" | { "size": n | "limit" | "limit+1" }, "unreliable": true,
//       "times": 200 }                             binary messages, each in a frame of its own; past the limit, sent
//                                                  past the SDK's own check
//   { "resync": "a" }, { "leave": "a" }            leave: space.leave, and the connection closes at once
//   { "drop": "a" }, { "resume": "a" }             the link drops, the member away until it resumes with its token
//   { "handover": "a", "to": "tv" }                a hands its own place to a new page, the member tv (handover.v1)
//   { "proof": "a" }                               a asks for a proof of itself (proof.v1), which it keeps (Go only)
//   { "app": "send", "to": …, "channel": …, "data": … }, { "app": "close" }   the app's service, as the rules, over the
//                                                  local socket (Go only); { "app": "member", "proof": "a", "member":
//                                                  { … } | "refused": "expired" } checks a's proof
//   { "wait": 2700 }
//
// Expectations, { "expect": "a", <what>: …, "within": ms } (3 s by default), each until it holds: "state" (the latest,
// its keys in order), "members" (the latest list, each entry with the fields given), "leader" (n, or null), "ack",
// "member" (its own place, the fields given), "features" (among those turned on), "message" / "binary" / "rejected"
// (the first of those not yet expected that matches), "closed" (its connection's close code, or { code, reason }),
// "open" (still connected), "time" (the space's clock answers near now), "nothing": [kinds] (none more of them
// came, within 200 ms). "@b" in an expectation is member b's id.
import { after, before, test } from 'node:test';
import { setEnvironment } from '../web/spaces/env.ts';
import { wakeable } from './support/members.ts';
import { run, scenarios } from './support/scenarios.ts';
import { startSkalet, type Skalet } from './support/skalet.ts';

let skalet: Skalet | undefined;
let front = '';
const restore: (() => void)[] = [];

before(async () => {
  skalet = await startSkalet();
  const listeners = await skalet.install('examples/shared-notes');
  front = listeners.find((l) => l.name === 'main')?.url ?? '';
  if (!front) throw new Error('shared-notes has no owner front: ' + JSON.stringify(listeners));
  // The SDK as a page on that front sees it: its address, and fetch with the Origin a browser would send.
  const host = new URL(front).host;
  restore.push(
    setEnvironment({
      location: () => ({ href: front + '/', protocol: 'http:', host }),
      fetch: () => (url, init) => fetch(new URL(url, front), { ...init, headers: { ...init.headers, origin: front } }),
    }),
    wakeable(),
  );
});

after(async () => {
  for (const undo of restore) undo();
  await skalet?.stop();
});

for (const s of scenarios()) {
  if (s.runners.includes('sdk')) {
    test('sdk: ' + s.name + ': ' + s.about, async () => {
      try {
        await run(s, { front });
      } catch (error) {
        const ended = skalet?.exited();
        throw ended ? new Error((error as Error).message + '\n' + ended) : error;
      }
    });
  }
  if (s.runners.includes('solo')) test('solo: ' + s.name + ': ' + s.about, () => run(s, 'solo'));
}

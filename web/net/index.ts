/**
 * @skalet/net: zirbel-net, moved into Skalet (MIT, see LICENSE beside this file). An app that brings its own netcode
 * uses it to share with the other members of a space, over the Spaces SDK's binary lane. Every app's front serves it,
 * bundled, as /.skalet/net.js. To make an app shared with a small adapter beside it, and keep the app itself free of
 * network code, use sync(). The rest, from connect() on, is the raw connection underneath, for apps with netcode of
 * their own.
 *
 * sync()
 *
 *   import { sync } from '/.skalet/net.js';
 *   const session = sync(globalThis.appHooks, { mode: 'predict' });
 *
 * sync(hooks, options) starts the app alone at once, as member 1. When the page's address names a space (a link's
 * #skalet.space=…), or options.join or options.space say where, it joins with spaces.join({ binary: true }), waits up
 * to timeout for it, and runs a mode against the app's hooks. It carries on alone when there is no space (or only a
 * local one), the space refuses it, none could be joined in time, or the space ends. It leaves the space when the page
 * goes away (pagehide), unless keepMember is set. It ticks by each frame's own time (requestAnimationFrame's
 * timestamp, not the moment its callback runs), so frames at an even rate get their ticks evenly.
 *
 *   snapshot (default), for arcade, casual and physics: the leader steps the app and sends each member the entities
 *     that changed since the state that member last confirmed (all of them on join and every `full` ms); others
 *     send inputs and draw the state, blended a little in the past.
 *   predict, for fast movement and racing: snapshot, and each screen applies its own numbered inputs at once; the
 *     leader applies one per tick (two while more than two wait; with none waiting, the member keeps its last input)
 *     and says which it reached, and the screen replays the rest on the leader's state and draws its own member
 *     between its last two ticks (blend). A screen keeps 4 s of inputs the leader hasn't applied, longer than an
 *     away leader keeps its role.
 *   actions, for turns, cards, boards and forms: actions go reliably to the leader, which checks them and numbers
 *     them; every member applies them in that order. Joins and leaves are entries too.
 *   lockstep, for deterministic simulations: each tick's inputs reach every member `delay` ticks ahead; every member
 *     steps the same app; the leader decides joins and leaves at ticks nobody has reached; a checksum every `check`
 *     ticks finds drift.
 *   events, for big or destructible worlds: actions, with the leader running the world: its changes are actions
 *     too, and a newcomer gets the world in chunks within the space's message limit, then the entries since.
 *
 * Observers (and agents, which have no binary lane) watch: no mode joins them, their input and actions are never
 * used, and they get what every member gets. The leader is the space's: the first participant, then, when it leaves
 * or is away 2.5 s, the lowest connected member, which may be an observer that then runs the app without a part in it.
 *
 * The hooks each mode uses (a hook a mode doesn't use is never called; alone, this screen's member is 1). In predict,
 * restore brings back everything predict reads, and predict only changes state: a follower plays the same inputs
 * again on each state, so effects in it repeat. input() is sampled each tick, in sync()'s own frame callback: read the
 * devices there. draw(alpha) comes each frame after the ticks where sync() steps the app, alpha (0 to 1) how far the
 * frame is from the last tick to the next.
 *
 *   Hook                               snapshot          predict           actions, events      lockstep
 *   me(id)                             yes               yes               yes                  yes
 *   join(id), leave(id)                leader (leave     leader (leave     every member,        every member,
 *                                      everywhere)       everywhere)       in order             at a tick
 *   simulate(on)                       yes               yes               events               -
 *   snapshot(), restore(state)         entities by key   entities by key   the state, for       the state, for
 *                                                                          newcomers (events:   newcomers
 *                                                                          also bytes)
 *   input(), control(id, input)        yes               yes               -                    yes
 *   step(dt)                           optional          yes               -                    yes
 *   draw(alpha)                        with step:        alone, leader     -                    yes
 *                                      alone, leader
 *   predict(input, dt), member(id)     -                 yes               -                    -
 *   blend(a, b, t, key),               optional          optional          -                    -
 *   interest(member, key, entity)
 *   validate(id, action),              -                 -                 yes                  -
 *   apply(id, action)
 *   checksum()                         -                 -                 -                    optional
 *
 * Options: mode; rate (states a second, 20); tick (ticks a second: 30, predict 60, lockstep 20); smooth (ms in the
 * past others are drawn); full (ms between full states, 10000); delay (lockstep's input delay in ticks, 2); check
 * (ticks between checksums); json (JSON text instead of binary); f32 (snapshot and predict: states and inputs with
 * pack32); codecs ({ state, input, action }, each { write(w, v), read(r) }); channels (the app's own message names);
 * timeout (ms, 10000); keepMember (a page that goes away keeps its member for the space's grace instead of leaving);
 * net (the simulator and overlay, as in ?net=); join (what spaces.join() gets: link, name, role, via: 'parent',
 * features, expect, WebSocket); space (a space the page joined itself, with binary: true).
 *
 * The session: id, net (null alone), ready (true once in a space), isLeader(), act(action) (actions and events),
 * send(channel, value, to?) and stream(…) on the app's channels, leave() (carries on alone), stop(), and the events
 * online (id, leaderId), offline (reason, message), leader (leading), away, back, drift, message (channel, value,
 * from). sync() keeps channels 0 to 15 (FIRST_CHANNEL is 16); the app's channels start at 16.
 *
 * Named channels, codecs
 *
 * channels(net, ['shot', 'chat'], { first, codec }) maps names to channels in the order they are declared, so every
 * member agrees without numbers chosen by hand: ch.send('shot', { x, y }), ch.stream(…), ch.on('shot', (value, from,
 * reliable) => …), ch.close(). Values go through a codec: pack (the default: binary and exact, one byte for whole
 * numbers below 240, keys as UTF-8, Uint8Array as it is), pack32 (the same, with numbers that aren't whole as 32-bit
 * floats: about 7 digits, 5 bytes instead of 9) or json.
 *
 * The network simulator and the stats overlay
 *
 * ?net=lag:120,jitter:30,loss:5,kbps:256,stats in a page's address, or sync(hooks, { net: 'lag:120,stats' }), puts a
 * simulated link under sync()'s connection: lag adds that many ms to the round trip (half each way), jitter up to that
 * many ms more each way at random, loss drops that percent of unreliable binary messages each way (reliable ones and
 * JSON-RPC, the clock's included, never), and kbps caps each way, so frames queue and the SDK drops stale unreliable
 * data behind the queue as it would on a slow link. Frames keep their order, as on a WebSocket. Closing goes at once,
 * after what is still on its way, so a page that unloads still leaves cleanly. Nothing is simulated unless asked.
 * stats shows a small overlay in the page's corner: the mode and member, the round trip, jitter, kB/s each way and
 * drops. With the raw connection: connect({ WebSocket: netsim({ lag: 120 }) }) and overlay(net).
 *
 * Connecting
 *
 *   import { connect, ALL, LEADER } from '/.skalet/net.js';
 *   const net = connect();                                  // the space in the page's address, with the binary lane
 *   net.on('message', (from, channel, r) => { if (channel === 16) { const x = r.f32(); } });
 *   net.send(ALL, 17, 'start');                             // reliable, ordered
 *   net.stream(LEADER, 16, net.begin().u16(seq).q16(x, 0, 960));   // unreliable, latest wins
 *
 * connect(options) joins with spaces.join({ binary: true, ...options }) (link, name, role, via, features, expect,
 * WebSocket), or rides options.space, a space the page joined itself with binary: true. Also: loopback (deliver your
 * own ALL and LEADER messages to yourself, handy when the leader also takes part), autoFlush: false (send only when
 * you call net.flush(), for example once per tick; by default everything sent during one task leaves together). The
 * SDK reconnects a dropped link by itself and resumes the same member, with its token in session storage where the
 * page has one.
 *
 * Events: net.on(name, listener) and net.off(name, listener)
 *
 *   open      { id, leaderId, peers }       In the space. peers maps the other members' numbers to their names.
 *   peer      id, name                      Someone joined.
 *   leave     id                            Someone left for good.
 *   away      id                            Someone's link dropped. The space holds the member for its grace.
 *   back      id                            Someone who was away is back.
 *   leader    leaderId                      The leader changed.
 *   message   from, channel, reader,        A binary message from member from (254: the rules). Read reader before
 *             reliable                      the listener returns, because it is reused.
 *   close     reason, message               The end: you called close(), the space refused you, or it closed. reason
 *                                           is the SDK's: left, closed, forbidden, expired…
 *   disconnect, resume                      Your own link dropped and came back; lane says 'ws' or 'none'.
 *
 * Sending
 *
 * net.send(to, channel, data) is reliable and ordered; net.stream(to, channel, data) is unreliable, so the latest
 * message wins: Skalet drops stream messages to a member whose connection is backed up or away, and payloads over
 * 1000 bytes go reliably instead. to is ALL (everyone else), LEADER (whoever leads now), RULES (the space's rules) or
 * a member's number; channel is 0 to 255. data is a string, a Uint8Array, an ArrayBuffer, a typed array, or a Writer:
 * net.begin() gives an empty Writer with u8, u16, u32, f32, f64, varint, str and q16 (a number in a range, in 16 bits);
 * read it back with the reader's methods of the same names, or reader.text() for a string. A message can be up to the
 * space's binaryBytes (1 MiB): send and stream throw for a larger one. net.close() leaves the space for good, and the
 * others see leave at once. Also: net.id, net.leaderId, net.isLeader(), net.member(id) (its role and kind); net.now(),
 * the space's clock, shared by every member; net.rtt; Interp, which smooths snapshots between updates; and
 * members(net), every member's number in order.
 *
 * Alone
 *
 * Without a space in the address, sync() carries on alone at once; connect() rides the SDK's local space, where what
 * goes to LEADER or to 1 comes back, and ALL reaches nobody. Where there is no Skalet at all the import of
 * /.skalet/net.js fails: wrap it in try/catch, start alone, and add the others when open arrives.
 */
/*! @skalet/net is zirbel-net, moved. Its licence, as in LICENSE beside this file:

   MIT License

   Copyright (c) 2026 The zirbel authors

   Permission is hereby granted, free of charge, to any person obtaining a copy
   of this software and associated documentation files (the "Software"), to deal
   in the Software without restriction, including without limitation the rights
   to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
   copies of the Software, and to permit persons to whom the Software is
   furnished to do so, subject to the following conditions:

   The above copyright notice and this permission notice shall be included in all
   copies or substantial portions of the Software.

   THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
   IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
   FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
   AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
   LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
   OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
   SOFTWARE.
 */
export { channels, type ChannelListener, type ChannelOptions, type Channels } from './channels.ts';
export { connect } from './client.ts';
export { Reader, Writer, type Payload } from './codec.ts';
export type { ConnectOptions, Connection, ConnectionEvents, Lane, OpenInfo, Stats } from './connection.ts';
export { clock } from './env.ts';
export { CHANNELS as FIRST_CHANNEL } from './hooks.ts';
export type { Hooks, ModeName, Session, SessionEvents, SyncOptions } from './hooks.ts';
export { Interp, lerp, type Sample } from './interp.ts';
export { members } from './members.ts';
export { netParams, netsim, type NetOptions, type NetSim, type SimSocket } from './netsim.ts';
export { overlay } from './overlay.ts';
export { json, pack, pack32, type Codec } from './pack.ts';
export { ALL, LEADER, LIMITS, MAX_CHANNEL, MAX_MEMBER, RULES, seqNewer, seqOk } from './protocol.ts';
export { sync } from './sync.ts';

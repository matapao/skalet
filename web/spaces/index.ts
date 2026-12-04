/**
 * Spaces, the browser client: what members of an app share, through Skalet. Every app's front serves it, bundled, as
 * /.skalet/spaces.js. A space is presence (who is here, who leads, messages between members), shared data
 * (shared-state-v1: each participant's one JSON value), or authoritative rules, which check every action.
 *
 *   import { spaces } from '/.skalet/spaces.js';
 *   const space = await spaces.join();             // the link in the page's address, or a local space without one
 *   space.member; space.members; space.state; space.leader;
 *   space.on('state', (state) => draw(state));
 *   space.on('message', (from, channel, data) => {});
 *   space.act({ x: 1, y: 0 });                     // to the rules
 *   space.send('all', 3, { cursor: [10, 20] });    // to the others, past the rules
 *   space.binary?.stream('leader', 16, bytes);     // the binary lane, when negotiated (join({ binary: true }))
 *   await space.leave();
 *
 *   const opened = await spaces.open({ rules: 'shared-state-v1', listener: 'guests', members: { participants: 8 } });
 *   opened.link;                                   // the secret link to hand out
 *
 *   const { link } = await space.handover();       // this member's place, for another device to open
 *   const proof = await space.proof();             // who this page is, for the app's own server to ask Skalet
 *
 *   spaces.bridge(iframe, space, { onLeave });     // a parent page shares its space with a sandboxed frame,
 *   const shared = await spaces.join({ via: 'parent' });   // which joins it like this, and never sees a secret
 */
import { bridge } from './bridge.ts';
import { joinViaParent } from './frame.ts';
import { info, open } from './http.ts';
import { env } from './env.ts';
import { parseLink } from './link.ts';
import { LocalSpace } from './local.ts';
import { RemoteSpace } from './remote.ts';
import type { JoinOptions, Space } from './types.ts';

async function join(options: JoinOptions = {}): Promise<Space> {
  if (options.via !== undefined) {
    if (options.via !== 'parent') throw new RangeError("Spaces: join()'s via is 'parent'.");
    return joinViaParent();
  }
  const link = parseLink(options.link ?? env.location()?.href ?? '');
  if (!link.space) return new LocalSpace(options);
  return RemoteSpace.join(link, options);
}

export const spaces = Object.freeze({ join, open, info, bridge });

export { SpaceError } from './rpc.ts';
export type { FrameLike } from './bridge.ts';
export type { WebSocketConstructor, WebSocketLike } from './env.ts';
export type {
  BinaryFrom,
  BinaryLane,
  BinaryListener,
  BinaryStats,
  BinaryTo,
  BridgeOptions,
  Bytes,
  Closed,
  ClosedReason,
  From,
  Handover,
  JoinOptions,
  Json,
  Kind,
  Limits,
  Member,
  MemberInfo,
  OpenOptions,
  Opened,
  RejectCode,
  Rejection,
  Role,
  Snapshot,
  Space,
  SpaceEvents,
  SpaceInfo,
  SpaceTime,
  StateUpdate,
  Status,
  To,
} from './types.ts';

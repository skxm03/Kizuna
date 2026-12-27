# ADR 0005: Host Controls Authorization, Permanent Removal, and Redis Control Event Sync

## Status
Accepted

## Context
Slice 7 introduces Host Controls (muting an Attendee, removing an Attendee, toggling the Screen Share Policy, and ending a Meeting for everyone) across `services/meeting`, `services/realtime`, LiveKit Cloud, and `apps/web`.

Three architectural constraints emerged from primary-source verification (`docs/research/livekit-host-controls.md`):
1. Browser Join Tokens previously granted `roomAdmin: true` to the Host, allowing a modified client to call LiveKit Twirp directly and bypass Postgres state and realtime notifications. Conversely, `services/meeting`'s `CreateServerToken` only carried `roomCreate: true`, which fails with `permission_denied` on participant-level RoomService RPCs (`GetParticipant`, `ListParticipants`, `MutePublishedTrack`, `RemoveParticipant`, `UpdateParticipant`).
2. LiveKit's `RemoveParticipant` only revokes a participant's *existing* Join Token (~60s window) and does not terminate their `services/realtime` WebSocket or block fresh joins; LiveKit's `DeleteRoom` can also be missed by transiently reconnecting clients, which may auto-create a ghost room using a cached Join Token. Meanwhile, Kizuna's **Realtime Token** has a 6-hour TTL, so `services/realtime` must independently reject reconnections from removed Attendees or to ended rooms across all pods.
3. At scale (multiple `services/meeting` and `services/realtime` replicas), control events must fan out to all realtime instances and remain canonically ordered with in-meeting chat without introducing synchronous `meeting -> realtime` HTTP coupling.

## Decision
1. **Server-Only LiveKit `RoomAdmin` Authorization:**
   Strip `RoomAdmin` (`false`) from all browser Join Tokens in `services/meeting`. All Host moderation requests go through authenticated REST endpoints on `services/meeting`, which verify `meeting.HostID == userID` against Postgres and mint short-lived room-scoped server tokens (`roomAdmin: true, room: "<room_name>"`) to invoke LiveKit `RoomService`.
2. **Redis Pub/Sub + Atomic Revocation Keys for Cross-Service Control Events:**
   `services/meeting` connects directly to the shared Redis instance (`github.com/redis/go-redis/v9`) and publishes **Control Events** (`control.participant_muted`, `control.participant_removed`, `control.screen_share_policy`, `control.meeting_ended`) via a single atomic Lua script that increments the room's canonical sequence counter (`kizuna:chat:seq:{room}`), publishes to `kizuna:chat:room:{room}`, and—for removals and room endings—writes 24-hour revocation keys (`kizuna:room:removed:{room}` Set and `kizuna:room:ended:{room}`). `services/realtime` checks these Redis keys during first-frame WebSocket auth and evicts matching live sockets with terminal close codes (`4003` removed, `4004` meeting ended). In `development`, `services/meeting` degrades gracefully to a no-op publisher if Redis is unreachable.
3. **Permanent Meeting-Scoped Removal & Authoritative State Semantics:**
   - **Removal** is persisted in a `meeting_removals(meeting_id, user_id, removed_by, removed_at)` table in `services/meeting`'s Postgres schema; `POST /api/v1/meetings/{id}/join` rejects removed users with `403 participant_removed`.
   - **Screen Share Policy** (`allow_screen_share BOOLEAN NOT NULL DEFAULT TRUE` on `meetings`) is enforced both at Join Token minting (`canPublishSources: ["camera", "microphone"]`) and mid-meeting via LiveKit `UpdateParticipant` (`["CAMERA", "MICROPHONE"]`), which immediately unpublishes active Attendee screen shares.
   - **Failure semantics:** Stateful actions (Remove, End, Screen Share Policy) treat Postgres + Redis as authoritative and execute LiveKit SFU calls best-effort so a LiveKit blip cannot block the Host from ending a meeting or banning a disruptive user. Stateless Mute (no DB state) fails loudly (`502`) if LiveKit fails so the Host is never falsely told an Attendee was muted.

## Considered Options
- **Internal HTTP push (`services/meeting` → `services/realtime`):** Avoids adding `go-redis` to `services/meeting`, but requires service discovery, internal auth plumbing, and still relies on Redis inside `services/realtime` for multi-pod fan-out and revocation persistence. Rejected in favor of direct Redis Pub/Sub for horizontal scalability.
- **Keep `roomAdmin: true` on Host browser Join Token:** Rejected because client-initiated LiveKit admin calls would bypass Postgres `meeting_removals`, `allow_screen_share`, and realtime synchronization.

## Consequences
- `services/meeting` now takes Redis as an external dependency (alongside Postgres and LiveKit Cloud) while preserving strict SQL database ownership (`services/realtime` remains SQL-free and LiveKit-free).
- Removed Attendees cannot rejoin via `/join` OR reconnect to live chat with a cached 6-hour Realtime Token, even across `services/realtime` pod restarts.
- `meeting.ended` control events immediately disconnect all clients (including transiently reconnecting peers), closing the LiveKit `auto_create` ghost-room edge case.

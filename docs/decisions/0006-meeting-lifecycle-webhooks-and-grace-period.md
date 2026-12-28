# ADR 0006: Meeting Lifecycle Recovery, LiveKit Webhooks, and Empty-Room Grace Period

## Status
Accepted (supersedes Section 5 of [ADR 0003](./0003-meeting-creation-and-access.md))

## Context
ADR 0003 §5 kept `active` meetings open indefinitely until the Host explicitly called `POST /api/v1/meetings/{id}/end`. In practice, student club meetings frequently end with everyone closing their browser tabs without clicking End, leaving meetings permanently `active`, and abandoned `scheduled` links accumulate indefinitely. Meanwhile, transient Wi-Fi drops, page refreshes, and laptop sleep cycles must allow participants (including the Host) to recover cleanly without losing the meeting or freezing the client UI.

Primary-source verification (`docs/research/livekit-lifecycle-webhooks.md`) also established two constraints:
1. LiveKit Cloud defaults `departure_timeout` to 20s and closes empty SFU rooms (`room_finished`), whereas a human-friendly Wi-Fi recovery window is 5 minutes.
2. `livekit-client@2.23.0` emits `RoomEvent.Disconnected` with `reason === undefined` when built-in reconnect retries exhaust or a Join Token expires while offline—requiring explicit client-side recovery rather than ignoring `undefined`.

## Decision
1. **Bounded Empty-Room Grace Period & Scheduled Expiration (Supersedes ADR 0003 §5):**
   - When an `active` Meeting reaches 0 connected participants, `services/meeting` records `empty_since` in Postgres. If any authorized participant rejoins before `EMPTY_ROOM_GRACE_PERIOD` (default `5m`) elapses, `empty_since` clears and the Meeting stays `active`. If the Host disconnects while Attendees remain, the Meeting stays `active` (the grace timer starts only at 0 total participants).
   - Unstarted `scheduled` Meetings automatically expire to `ended` `SCHEDULED_MEETING_TTL` (default `24h`) after `COALESCE(scheduled_for, created_at)`.
2. **Hybrid LiveKit `CreateRoom` + Postgres Authoritative Sweeper:**
   - When the Host activates a Meeting, `services/meeting` calls best-effort LiveKit `CreateRoom` with `departure_timeout = 60s` (`empty_timeout = 300s`) to prevent SFU Room SID churn during quick refreshes.
   - `services/meeting` runs a periodic background sweeper (default every `30s`) that finds `active` meetings with `empty_since <= NOW() - gracePeriod`. When LiveKit is configured, the sweeper double-checks `ListParticipants` before ending: if `> 0` participants are connected (e.g., a dropped `participant_joined` webhook), it clears `empty_since` and aborts; if LiveKit is transiently unreachable, it skips and retries on the next tick.
   - Termination executes an atomic conditional `UPDATE meetings SET status = 'ended', ended_at = NOW() WHERE id = $1 AND status = 'active' AND empty_since IS NOT NULL AND empty_since <= $2`, ensuring only one replica wins in multi-instance deployments, emits `control.meeting_ended` via Redis, and calls best-effort LiveKit `DeleteRoom`.
3. **Idempotent LiveKit Webhook Processing (Stdlib Go):**
   - Expose `POST /api/v1/webhooks/livekit` on `services/meeting` (bypassing browser `RequireCSRF` and user `RequireAuth`, routed separately in Nginx from browser rate limits).
   - Verify LiveKit's bare HS256 JWT (`Authorization` header without `Bearer ` prefix), `iss == LIVEKIT_API_KEY`, `nbf`/`exp`, and constant-time standard-Base64 SHA-256 checksum of the exact raw body bytes.
   - Deduplicate at-least-once deliveries in Postgres (`webhook_events(event_id PRIMARY KEY)` via `INSERT ... ON CONFLICT DO NOTHING`) and process `room_started`, `room_finished`, `participant_joined`, `participant_left`, and `participant_connection_aborted` monotonically (`ended` meetings never regress).
4. **Client Reconnection & Post-Sleep Recovery:**
   - Classify `reason === undefined` and transient network reasons as recoverable disconnects (never silent no-ops), attempt one silent `POST /join` token refresh + reconnect (transitioning directly to `ENDED` or `REMOVED` on `410`/`403`), and fall back to an offline-aware Connection Lost screen that automatically retries when `window` fires `'online'`.

## Consequences
- Abandoned `active` and `scheduled` meetings self-clean cleanly across multiple `services/meeting` replicas with zero extra infrastructure (no Redis locks or external job queues).
- A dropped `participant_joined` webhook cannot terminate an occupied meeting because the sweeper verifies LiveKit occupancy before ending.
- LiveKit Cloud must be configured with the webhook URL `https://<host>/api/v1/webhooks/livekit` in staging/production; local dev without webhooks still triggers `empty_since` via explicit `POST /leave`.

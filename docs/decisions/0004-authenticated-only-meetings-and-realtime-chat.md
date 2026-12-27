# ADR 0004: Authenticated-Only Meetings & Ephemeral WebSocket Realtime Chat

## Status
Accepted (supersedes Section 3 of [ADR 0003](./0003-meeting-creation-and-access.md))

## Context
Slice 6 introduces WebSocket-backed Realtime Chat in `services/realtime` (which maintains no PostgreSQL connection per `docs/architecture/overview.md`), and Slice 7 will introduce Host Controls over the same realtime channel. Supporting unauthenticated Guests complicated WebSocket authentication, opened unauthenticated token-minting abuse on `POST /api/v1/meetings/{id}/join`, and added guest-only edge cases across every meeting feature. Additionally, student clubs require verified member identities for both meetings and in-meeting chat.

## Decision
1. **Authenticated-Only Meetings (Remove Unauthenticated Guests):**
   Supersedes ADR 0003 §3. Every participant (Host and Attendee) must sign in with Google OAuth before viewing or joining a meeting. Navigating to `/meetings/{room_name}` while signed out redirects through `/login` and returns the user to the meeting room after authentication. `POST /api/v1/meetings/{id}/join` requires a valid authenticated access token.
2. **Room-Scoped Realtime Token + First-Frame WebSocket Auth:**
   `POST /api/v1/meetings/{id}/join` mints a 6-hour HS256 **Realtime Token** (signed with the shared `JWT_SECRET`, carrying `sub`, `name`, `room`, and `role`) alongside the LiveKit **Join Token**. Clients open `/ws/meetings/{room_name}` (with strict `Origin` validation on upgrade) and authenticate via the first WebSocket frame (`{"type":"auth","token":"..."}` within a 5s deadline), keeping tokens out of URLs and proxy logs while giving `services/realtime` verified identity, display name, room membership, and role with zero database lookups.
3. **Ephemeral Live-Broadcast Chat (No Stored History, No Export):**
   In-meeting chat is strictly live-broadcast and ephemeral, matching standard Google Meet behavior. `services/realtime` assigns a monotonic per-room sequence number (`seq`) atomically via Redis Lua (`INCR` + `EXPIRE` + `PUBLISH`) for canonical cross-instance ordering, with an in-memory fallback when Redis is unavailable. Late joiners see only messages sent after they connect, and chat is discarded when the room ends (no chat persistence or export).

## Consequences
- Eliminates unauthenticated guest token-minting abuse on `/join` and ensures every participant has a verified identity for Slice 6 Chat and Slice 7 Host Controls.
- Preserves strict database ownership (`services/realtime` stays SQL-free) and avoids URL token leakage.
- Visiting a shared meeting link now requires a Google sign-in step (with seamless post-login redirect back to `/meetings/{room_name}`).

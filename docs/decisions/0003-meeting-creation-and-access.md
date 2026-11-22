# ADR 0003: Meeting Creation, Access Control, and Lifecycle Management

## Status
Accepted

## Context
Slice 2 requires meeting creation, Google Meet style join links, guest access, host identification, participant authorization, and meeting state persistence in `services/meeting`. We must balance low friction for student club members (including non-account guests) with clear host authority and resilience against transient network drops.

## Decision
1. **Google Meet Slug Generation (`room_name`)**:
   Meetings retain an internal UUID primary key, but generate a unique 10-character kebab-case slug (`abc-defg-hij`, 3-4-3 lowercase letters) stored in `room_name`. Public URLs and API lookups support both the slug and the UUID.
2. **Host-Gated Meeting Activation**:
   A meeting is created in `scheduled` state. Attendees and guests attempting to join prior to the host receive a waiting status (`waiting_for_host`). The meeting transitions to `active` (`started_at = NOW()`) only when the host joins.
3. **Guest Participation via Ephemeral Identity**:
   Unauthenticated guests may join active meetings by providing a display name. The service generates an ephemeral UUID identity (`guest-<uuid>`) and mints an attendee LiveKit join token.
4. **On-Demand LiveKit SFU Token Minting**:
   LiveKit tokens are generated on-demand in Go standard library HMAC-SHA256 without synchronous LiveKit Cloud REST calls during meeting creation. The room is instantiated automatically by LiveKit SFU when the host connects.
5. **Resilient Active State vs. Explicit Termination**:
   The meeting ends permanently (`status = 'ended'`, `ended_at = NOW()`) only when the host explicitly calls the end meeting endpoint (`POST /api/v1/meetings/{id}/end`). If all participants disconnect or leave (e.g. transient Wi-Fi dropouts), the meeting remains `active` and joinable until explicitly ended by the host.

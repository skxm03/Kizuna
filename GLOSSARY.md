# Kizuna Domain Glossary

Kizuna is a video conferencing and collaboration platform designed for student clubs, combining real-time audio/video meetings with shared Minutes of Meeting (MoM).

## Language

**Meeting**:
A persistent gathering entity with metadata, host ownership, and lifecycle status (`scheduled`, `active`, `ended`).
_Avoid_: Session, call, conference

**Room Name**:
A unique, human-friendly 10-character kebab-cased slug (`abc-defg-hij`) that identifies the meeting in URLs and routes WebRTC media on LiveKit Cloud.
_Avoid_: Meeting code, channel name, room ID

**Host**:
The authenticated user who created the meeting (`host_id`). Holds sole authority to start the meeting, manage room privileges, and terminate the meeting for all participants.
_Avoid_: Moderator, admin, owner

**Attendee**:
An authenticated user who joins a meeting created by another user. All meeting participants must be authenticated (unauthenticated guests are not supported; see ADR 0004).
_Avoid_: Member, viewer, subscriber, guest

**Join Token**:
A short-lived cryptographically signed LiveKit JWT containing participant identity and WebRTC room grants.
_Avoid_: Access token, conference ticket

**Realtime Token**:
A room-scoped HS256 JWT minted by the meeting service on join, carrying verified user identity, display name, Room Name, and role for authenticating WebSocket connections to the realtime service.
_Avoid_: Socket key, chat token

**Meeting Lifecycle**:
The monotonic state progression of a meeting: `scheduled` → `active` → `ended`. Once `ended`, a meeting is closed permanently; unstarted `scheduled` meetings expire 24 hours after their scheduled start time (or creation time if unscheduled), and `active` meetings end either via Host termination or after the Empty-Room Grace Period elapses.
_Avoid_: Meeting status flow, room states

**Empty-Room Grace Period**:
The bounded window (default 5 minutes) during which an active Meeting with zero connected participants stays joinable before automatic termination.
_Avoid_: Idle timeout, abandonment timer

**Webhook Event**:
A signed, at-least-once lifecycle notification delivered by LiveKit Cloud when room or participant connectivity changes.
_Avoid_: Callback, SFU ping

**Control Event**:
A server-authorized realtime signal broadcast to a meeting room when the Host changes moderation state (muting an Attendee, removing an Attendee, updating the Screen Share Policy, or ending the Meeting).
_Avoid_: Command, admin message, moderation packet

**Removal**:
The permanent ejection of an Attendee from a specific Meeting by the Host, revoking their media and realtime access and preventing them from rejoining that Meeting.
_Avoid_: Kick, ban, eviction

**Screen Share Policy**:
A per-Meeting Host setting controlling whether Attendees are permitted to share their screen. The Host is always permitted to share.
_Avoid_: Presentation lock, share permission

**Invitation**:
A Host-issued record targeting a specific email address for a Meeting, carrying one unique Invitation Link and tracking delivery and acceptance state (`pending`, `sent`, `failed`, `accepted`, `revoked`).
_Avoid_: Invite ticket, email blast, guest pass

**Invitation Link**:
A unique, opaque URL (`/invite/{token}`) delivered in an Invitation email that authenticates the recipient, records acceptance, and directs them into the Meeting's Room Name. Distinct from the general shareable Meeting link (`/meetings/{room_name}`), which remains open to any authenticated user.
_Avoid_: Magic link, join code, room URL

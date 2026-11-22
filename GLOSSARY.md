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
An authenticated user who has joined a meeting created by another user.
_Avoid_: Member, viewer, subscriber

**Guest**:
An unauthenticated participant who provides a display name and joins a meeting without a Google OAuth account.
_Avoid_: Anonymous user, visitor

**Join Token**:
A short-lived cryptographically signed LiveKit JWT containing participant identity and WebRTC room grants.
_Avoid_: Access token, conference ticket

**Meeting Lifecycle**:
The linear state progression of a meeting: `scheduled` → `active` → `ended`. Once `ended`, a meeting is closed permanently.
_Avoid_: Meeting status flow, room states

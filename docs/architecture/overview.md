# Kizuna Architecture Overview — Phase 1

This document outlines the system architecture and engineering boundaries for **Kizuna**, a meeting platform designed for student clubs.

## 1. High-Level Architecture

Kizuna is built around modular, independently deployable backend microservices, a single-page React frontend, and an external SFU cloud service for WebRTC media transport.

```text
┌────────────────────────────────────────────────────────┐
│                   Web Client (React)                   │
└───────┬───────────────────┬────────────────────┬───────┘
        │ HTTP / REST       │ WebSocket          │ WebRTC Media
        ▼                   ▼                    ▼
┌───────────────┐   ┌───────────────┐   ┌────────────────┐
│  API Service  │   │   Realtime    │   │ LiveKit Cloud  │
│  (Port 8080)  │   │ (Port 8082)   │   │     (SFU)      │
└───────┬───────┘   └───────┬───────┘   └───────▲────────┘
        │                   │                   │
        │ PostgreSQL        │ Redis             │ Auth Tokens
        │ (Auth/Users)      │ (PubSub/Presence) │ & Webhooks
        ▼                   ▼                   │
┌───────────────┐   ┌───────────────┐   ┌───────┴────────┐
│  PostgreSQL   │   │     Redis     │   │ Meeting Service│
│               │   │               │   │  (Port 8081)   │
└───────────────┘   └───────────────┘   └────────────────┘
```

---

## 2. Service Responsibilities

### API Service (`services/api`) — Port 8080
- **Responsibilities**:
  - Authentication and identity management.
  - User profile management.
  - Session verification.
  - Meeting invitations and transactional email dispatches.
- **Database Ownership**:
  - Manages `users`, `sessions`, and `invitations` tables in PostgreSQL.
- **External Dependencies**:
  - PostgreSQL database.
  - Email transport service (SMTP / transactional provider).

### Meeting Service (`services/meeting`) — Port 8081
- **Responsibilities**:
  - Meeting creation and scheduling.
  - Meeting lifecycle transitions (`scheduled` -> `active` -> `ended`).
  - Access control and host privilege evaluation.
  - LiveKit Cloud integration (token generation, room creation/termination).
- **Database Ownership**:
  - Manages `meetings` and `participants` tables in PostgreSQL.
- **External Dependencies**:
  - PostgreSQL database.
  - Redis (Control Event publishing & revocation state per ADR 0005).
  - LiveKit Cloud REST API & WebRTC token signer.

### Realtime Service (`services/realtime`) — Port 8082
- **Responsibilities**:
  - Active WebSocket client connection management.
  - In-meeting text chat broadcasting.
  - Live participant presence tracking.
  - Pub/sub fan-out across instances.
- **State Ownership**:
  - In-memory client connection hub.
  - Redis for ephemeral room presence and cross-node pub/sub.
- **External Dependencies**:
  - Redis instance / cluster.

---

## 3. Database Ownership Boundaries

- **Zero Direct Cross-Service Table Access**:
  - The API service does not mutate or query `meetings` or `participants`.
  - The Meeting service does not mutate or query `sessions` or `users`.
  - The Realtime service maintains no direct SQL database connection; it relies on Redis for state cache and event fanout.
- Any future data exchange between services must occur through explicit REST APIs, gRPC, or asynchronous domain events.

---

## 4. External LiveKit Cloud Dependency

- **WebRTC Transport**:
  - Kizuna does not host or deploy an SFU or WebRTC media server.
  - All real-time media streams (microphone, camera, screen share) flow directly between clients and **LiveKit Cloud**.
- **Security & Authorization**:
  - The Meeting service generates cryptographically signed LiveKit JWTs containing room grants and participant identities.
  - The web client receives the join token from the Meeting service and uses the LiveKit Client / React SDK to establish peer connections with the LiveKit SFU.

---

## 5. Frontend & Backend Communication

- **REST APIs**:
  - Used for resource management: authentication, meeting lifecycle, invitation acceptance.
- **WebSockets**:
  - Used for transient collaborative meeting state: chat messages, active participant presence indicators, meeting end notifications.
- **LiveKit SDK**:
  - Direct connection between browser and LiveKit Cloud SFU for audio, video, and screen share tracks.

---

## 6. Intended Service Communication Boundaries

- During Phase 1, each service remains independently runnable and testable.
- Internal packages within each service are private to that service's Go module and are never imported by another service.
- High-level interface contracts (OpenAPI specifications, Protobuf definitions, JSON schema definitions) reside centrally under `packages/contracts/`.

---

## 7. Authentication & Session Architecture

Kizuna uses a hybrid authentication design:

- **Identity Provider**: Google OAuth 2.0 with PKCE (RFC 7636). Successful callback auto-provisions user records in PostgreSQL.
- **Access Tokens**: Short-lived (15 minutes) signed JWTs carrying user IDs. Downstream services (`meeting`, `realtime`) verify signatures offline with a shared HMAC secret.
- **Refresh Tokens**: 32-byte opaque strings valid for 30 days, rotated on each refresh. PostgreSQL stores SHA-256 hashes in `sessions`. Presenting an already-rotated token outside a 10-second grace window flags breach reuse and revokes the session family.
- **Cookie Transport**: Stored in `httpOnly` cookies (`__Host-` prefixed in production). Access tokens use `SameSite=Lax`. Refresh tokens use `SameSite=Strict` scoped to `/api/v1/auth`.
- **CSRF Defense**: Mutating endpoints enforce W3C Fetch Metadata (`Sec-Fetch-Site != cross-site`), origin checking, and required `X-Kizuna-Client: web` headers.
- **Reverse Proxy**: Caddy routes `/api/v1/auth/` and `/api/v1/invitations` to `api:8080`, `/api/v1/meetings/` and `/api/v1/webhooks/livekit` to `meeting:8081`, and `/ws/` to `realtime:8082` under a single origin (with automatic HTTPS and static SPA serving in production).


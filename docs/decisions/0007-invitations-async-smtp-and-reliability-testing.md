# ADR 0007: Invitations Ownership, Async SMTP Dispatch, and Reliability Testing

## Status
Accepted

## Context
Slice 9 completes Phase 1 with email invitations, tracked invitation links, consistent error handling, and real-infrastructure integration, load (10/25/40 participants), and recovery testing.

Three architectural tensions had to be settled:
1. `docs/architecture/overview.md` assigns `invitations` and transactional email to `services/api` (with zero direct cross-service DB table access), whereas `services/meeting` owns `meetings` (`title`, `room_name`, `host_id`, `status`).
2. Student club members often receive invitations at a `.edu` club roster email while signing into Google OAuth with a personal Gmail account, and plain `/meetings/{room_name}` links are already open to any authenticated user per ADR 0004.
3. Existing Nginx limits (`limit_conn ws_per_ip 10`, `meetings_api rate=10r/s burst=20`) reject participants 11–40 behind shared campus NAT, and all existing Go tests run against in-memory fakes rather than real PostgreSQL, Redis, Nginx, and SMTP.

## Decision
1. **Keep Invitations in `services/api` with Internal HTTP Lookup to `services/meeting`:**
   - Preserves `docs/architecture/overview.md` strict database ownership (no cross-service SQL joins on `meetings`).
   - Expose invitation endpoints under `/api/v1/invitations` routed to `services/api` in Nginx (avoiding regex routing conflicts with `/api/v1/meetings`).
   - `services/api` validates meeting existence, active/scheduled status, and Host ownership by calling `GET {MEETING_SERVICE_URL}/api/v1/meetings/{id}` forwarding the caller's verified access JWT—requiring zero new internal secrets or private meeting endpoints.
2. **Tracked `/invite/{token}` Links + Open `/meetings/{room_name}` Links (Host-Only Invites, Auth-First Soft Match):**
   - Only the Meeting Host may create, list, resend, or revoke invitations for a Meeting (max 20 emails per batch, max 100 active invitations per Meeting).
   - Each Invitation mints a 32-byte `crypto/rand` opaque token encoded with `base64.RawURLEncoding` (matching `sanitizeRedirectPath`) and persists only its SHA-256 `token_hash` in Postgres.
   - Opening `/invite/{token}` requires authentication first (`ProtectedRoute` redirects to `/login?redirect=/invite/{token}` so meeting metadata is never leaked unauthenticated). Once signed in, the first authenticated redeemer accepts via `POST /api/v1/invitations/accept` (passing `token` in the JSON body so secrets never land in URL/proxy logs), binding `accepted_by_user_id` and `accepted_at` and redirecting to `/meetings/{room_name}` unless the Invitation was revoked, expired, already redeemed by a different user (`409`), or the Meeting has ended (`410 Gone`). Plain `/meetings/{room_name}` links remain open to any authenticated user.
3. **Persist-First Async Email Delivery (`202 Accepted`) via Stdlib `net/smtp` + Mailpit:**
   - `POST /api/v1/invitations` and `POST /api/v1/invitations/{id}/resend` persist invitation records (`status = 'pending'`) first, then dispatch emails asynchronously via a bounded background worker pool (5 concurrent sends, 10s per-send context deadline via `conn.SetDeadline` + `context.AfterFunc`, drained cleanly on `SIGTERM`) and return `202 Accepted`.
   - Workers update each row to `sent` (`sent_at`) or `failed` (`last_error`), visible in `GET /api/v1/invitations?meeting_id={id}` with one-click Resend.
   - `services/api/internal/email` implements two adapters behind `email.Sender`: stdlib `net/smtp` (supporting `starttls` port 587, implicit `tls` port 465, and plain `none` port 1025 for Mailpit, with strict CRLF header-injection rejection and RFC 2047 UTF-8 `Subject` encoding) and a structured Log fallback when SMTP is unconfigured in dev. Mailpit (`axllent/mailpit:v1.24`) runs in `docker-compose.yml` for local dev and automated integration tests.
4. **Campus-NAT Nginx Sizing + Build-Tagged Integration, k6 Load (10/25/40), and Recovery Suites:**
   - Raise Nginx limits for 40+ student club members behind one NAT IP: `ws_per_ip 100` (app-level `RoomHub` enforces `maxClientsPerUserPerRoom = 3`), `meetings_api rate=30r/s burst=60 nodelay`, and add `invitations_api rate=5r/s burst=15 nodelay`.
   - Keep `make test` fast and fake-backed for unit CI; add real-infrastructure targets `make test-integration` (`//go:build integration` against Postgres, Redis, Mailpit, and live services), `make test-load` (`k6/websockets` at 10, 25, and 40 VUs with hard SLO thresholds: join p95 < 500ms & < 1% errors, WS connect 100%, chat fanout p95 < 300ms with 0 lost messages), and `make test-recovery` (Redis restart, `realtime` restart, `meeting` restart + sweeper resume, and webhook storm + grace-period cancellation). LiveKit Cloud SFU media testing remains an optional manual runbook (`lk load-test`).

## Consequences
- `services/api` depends on `MEETING_SERVICE_URL` at runtime for invitation operations; if `services/meeting` is unreachable, invitation endpoints fail cleanly with `502 Bad Gateway` (`meeting_service_unavailable`) without breaking auth.
- Because dispatch is asynchronous (`202 Accepted`), SMTP failures surface on invitation status polling (`failed`) rather than blocking the Host's request; an abrupt `SIGKILL` could leave an unsent row in `pending` until the Host clicks Resend.
- Zero external Go dependencies are added for email delivery or load testing (`net/smtp` stdlib + locally installed `k6`).

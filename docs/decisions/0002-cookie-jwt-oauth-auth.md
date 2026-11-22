# ADR 0002: Cookie-Based JWT and Google OAuth Authentication

## Status
Accepted

## Context
Kizuna requires an authentication mechanism supporting independent microservices (`api`, `meeting`, `realtime`) and a single-page React frontend. We must balance low-latency verification for WebSocket connections and RPCs against session revocation capabilities and browser security against XSS and CSRF.

## Decision
1. **Google OAuth 2.0 with PKCE as sole Identity Provider**: We will not maintain custom passwords or email verification flows in Phase 1. Google is the sole authoritative IdP using Authorization Code flow with PKCE (RFC 7636) and `email_verified` assertion.
2. **Hybrid Token Architecture**:
   - **Access Token**: Stateless signed JWT (HS256/RS256) valid for 15 minutes, passed via `__Host-access_token` HttpOnly cookie. Microservices (`meeting`, `realtime`) verify token signatures offline without database lookups.
   - **Refresh Token**: Opaque 32-byte cryptographic string valid for 30 days, passed via `__Host-refresh_token` HttpOnly cookie restricted to path `/api/v1/auth`. Stored as a SHA-256 hash in PostgreSQL `sessions`.
3. **Single-Use Refresh Token Rotation (RTR)**: Every refresh request invalidates the presenting token and issues a new one. Reusing an invalidated token triggers breach detection and immediate session revocation. A 10-second grace window is granted to absorb concurrent React SPA requests.
4. **Defense-in-Depth CSRF Mitigation**: Mutating endpoints enforce W3C Fetch Metadata (`Sec-Fetch-Site != cross-site`), strict Origin matching, and mandatory client header `X-Kizuna-Client: web`.


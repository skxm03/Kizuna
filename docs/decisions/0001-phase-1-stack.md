# ADR 0001: Phase 1 Technology Foundation

## Status
Accepted

## Context
Kizuna requires a solid, maintainable, production-ready foundation for meeting infrastructure. Key architectural requirements include fast startup, high concurrency, strict type boundaries on the backend, lightweight modern frontend tooling, and offloaded WebRTC complexity.

## Decision
1. **Frontend**: React + JavaScript (ES Modules, JSX) using Vite and Tailwind CSS. TypeScript is explicitly prohibited on the frontend to keep rapid prototyping flexible and reduce build overhead.
2. **Backend**: Independent Go microservices (`api`, `meeting`, `realtime`) each maintaining their own `go.mod` and domain encapsulation.
3. **Database**: PostgreSQL with `pgx` and `goose` migrations. Redis for real-time pub/sub and ephemeral presence.
4. **Media Infrastructure**: LiveKit Cloud handles SFU media transport.


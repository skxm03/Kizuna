# Kizuna (絆) — Video Meetings & Notes

Kizuna is a video conferencing and collaboration platform where real-time meetings, scheduling, host access controls, and Minutes of Meeting (MoM) notes live together.

---

## 1. Technology Stack

### Frontend (`apps/web`)
- **Core**: React 19, JavaScript (ES Modules), JSX (strictly JavaScript, zero TypeScript).
- **Build Tooling**: Vite with `@tailwindcss/vite` (Tailwind CSS v4).
- **Routing & HTTP**: React Router v7, Axios.
- **WebRTC & Realtime**: LiveKit Client SDK & `@livekit/components-react`.
- **Icons**: Lucide React.
- **Quality & Linting**: ESLint flat config, Prettier, Node built-in test runner.

### Backend Microservices (`services/`)
- **Language**: Go 1.26+
- **Architecture**: Three independently deployable Go modules:
  - `services/api` (Port 8080): Kael OIDC auth, sessions, user provisioning, SMTP email & `.ics` meeting invitations.
  - `services/meeting` (Port 8081): Meeting lifecycle, scheduling, host access controls (`open` / `approval`), LiveKit integration, webhooks.
  - `services/realtime` (Port 8082): WebSockets, in-meeting chat, and host control/join-request fan-out.
- **Database & Cache**: PostgreSQL 16 (`jackc/pgx/v5`), Redis 7 (`redis/go-redis/v9`).

### Infrastructure & External Services
- **Auth Provider**: Kael OIDC (`https://api.kael.devclubxnst.com`) with confidential PKCE S256, `state`, `nonce`, and RS256 JWKS verification.
- **Media SFU**: LiveKit Cloud.
- **Local Dev**: Docker Compose (PostgreSQL 16, Redis 7, Mailpit, Caddy reverse proxy).
- **CI**: GitHub Actions (`.github/workflows/ci.yml`).

---

## 2. Repository Structure

```text
kizuna/
├── apps/web/                              # React + Vite frontend
├── services/
│   ├── api/                               # Auth, sessions & email invitations (:8080)
│   ├── meeting/                           # Meeting lifecycle & LiveKit bridge (:8081)
│   └── realtime/                          # WebSocket chat & control sync (:8082)
├── infrastructure/reverse-proxy/          # Caddy reverse proxy config (dev & prod)
├── docs/                                  # Architecture overview & ADRs
├── tests/                                 # Load (k6) and cross-service reliability suites
├── scripts/                               # Backup & load-test helper scripts
├── docker-compose.yml                     # Local dev stack
├── docker-compose.prod.yml                # Production deployment stack
├── Makefile                               # Root orchestration commands
├── .env.example                           # Local dev environment template
└── .env.prod.example                      # Production environment template
```

---

## 3. Prerequisites

- **Go**: `1.26+`
- **Node.js**: `v20+` (`v22` recommended) and `npm v10+`
- **Docker & Docker Compose**

---

## 4. Setup & Running Locally

1. **Clone and configure**:
   ```bash
   git clone <your-kizuna-repo-url> kizuna
   cd kizuna
   cp .env.example .env
   ```
   Fill in `KAEL_CLIENT_ID`, `KAEL_CLIENT_SECRET`, and `LIVEKIT_*` in `.env`, and register `http://localhost:8080/api/v1/auth/callback` in your Kael client settings.

2. **Install frontend dependencies**:
   ```bash
   npm --prefix apps/web install
   ```

3. **Run backend stack in Docker** (PostgreSQL, Redis, Mailpit, API, Meeting, Realtime, Caddy proxy):
   ```bash
   make dev-backend
   ```

4. **Run the frontend** (in another terminal):
   ```bash
   make dev-web
   ```
   Open `http://localhost:5173`.

---

## 5. Available Make Commands

| Command | Purpose |
|---|---|
| `make dev-backend` | Runs PostgreSQL, Redis, Mailpit, all Go services (Air reload), and Caddy in Docker |
| `make stop-backend` | Stops Docker Compose services |
| `make dev-infra` | Starts only PostgreSQL and Redis |
| `make dev-api` / `dev-meeting` / `dev-realtime` | Runs an individual Go service locally |
| `make dev-web` | Starts the Vite dev server on `:5173` |
| `make test` | Runs all Go service tests with `-race` |
| `make test-web` | Runs frontend Node unit tests |
| `make lint` | Runs ESLint and `go vet` across all services |
| `make build` | Builds frontend bundle and all Go binaries |
| `make clean` | Removes compiled binaries and build outputs |

---

## 6. Deployment (GitHub Actions -> GHCR -> VPS)

Pushes to `main` first run [`.github/workflows/ci.yml`](.github/workflows/ci.yml). Once CI passes, [`.github/workflows/deploy.yml`](.github/workflows/deploy.yml) builds and pushes all 4 images (`api`, `meeting`, `realtime`, `web`) to GHCR and deploys them to `/opt/kizuna` on your VPS via SSH.

**Required GitHub Actions secrets:**
- `VPS_HOST` — VPS IP or hostname
- `VPS_USER` — SSH user on the VPS
- `VPS_SSH_KEY` — private SSH deploy key
- `ENV_FILE` — full production `.env` contents (see `.env.prod.example`)
- `GHCR_READ_TOKEN` *(optional)* — PAT with `read:packages` if your GHCR packages are private
- `VPS_PORT` *(optional)* — SSH port (defaults to `22`)

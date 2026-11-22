# Kizuna (絆) — Meeting Platform for Student Clubs

> **Phase 1: Meeting Infrastructure Foundation**

Kizuna is a production-oriented video conferencing and collaboration platform designed for student clubs, where real-time meetings and their associated Minutes of Meeting (MoM) documents live together seamlessly.

Phase 1 focuses on building the core meeting infrastructure: WebRTC media routing powered by LiveKit Cloud, distributed Go microservices, real-time WebSocket state distribution, and a modern React single-page frontend.

---

## 1. Technology Stack

### Frontend (`apps/web`)
- **Core**: React 19, JavaScript (ES Modules), JSX.
- **Strict JavaScript Enforcement**: Zero TypeScript in the frontend.
- **Build Tooling**: Vite with `@tailwindcss/vite` (Tailwind CSS v4).
- **Routing**: React Router v7.
- **State & Data Fetching**: TanStack Query v5, Zustand v5, Axios.
- **WebRTC & Realtime**: LiveKit Client SDK & LiveKit React Components (`@livekit/components-react`).
- **Icons**: Lucide React.
- **Quality & Linting**: ESLint flat config (`eslint-plugin-react`, `eslint-plugin-react-hooks`, `eslint-plugin-react-refresh`), Prettier.

### Backend Microservices (`services/`)
- **Language**: Go 1.24+
- **Architecture**: Three independently deployable Go modules:
  - `services/api` (Port 8080): Authentication, users, sessions, invitations.
  - `services/meeting` (Port 8081): Meeting lifecycle, access control, LiveKit integration.
  - `services/realtime` (Port 8082): WebSockets, ephemeral presence, in-meeting chat.
- **Logging**: Standard library structured logging (`log/slog`).
- **Router**: Go standard `net/http` and `http.ServeMux`.
- **Database Connectivity**: `jackc/pgx/v5` connection pooling.
- **Migrations**: Goose (`migrations/` directory per SQL service).
- **Cache & Pub/Sub**: Redis with `redis/go-redis/v9`.

### Infrastructure & External Services
- **Media SFU**: LiveKit Cloud (handles WebRTC transport, peer negotiation, and media relay).
- **Local Dev Infrastructure**: Docker Compose (PostgreSQL 16, Redis 7).
- **CI / Quality Assurance**: GitHub Actions workflow (`.github/workflows/ci.yml`).

---

## 2. Repository Structure

```text
kizuna/
├── apps/
│   └── web/                               # React + Vite frontend application
│       ├── public/
│       ├── src/
│       │   ├── app/                       # Router, providers, and layouts
│       │   │   ├── router/
│       │   │   ├── providers/
│       │   │   └── layouts/
│       │   ├── features/                  # Feature slices (auth, meetings, etc.)
│       │   │   ├── auth/
│       │   │   ├── meetings/
│       │   │   ├── participants/
│       │   │   ├── chat/
│       │   │   └── invitations/
│       │   ├── components/                # UI and shared layout components
│       │   │   ├── ui/
│       │   │   └── shared/
│       │   ├── hooks/
│       │   ├── lib/
│       │   ├── services/
│       │   ├── stores/
│       │   ├── utils/
│       │   ├── styles/
│       │   └── main.jsx                   # Application entry point
│       ├── index.html
│       ├── vite.config.js
│       ├── eslint.config.js
│       ├── .prettierrc
│       └── package.json
│
├── services/
│   ├── api/                               # Auth & User management service (Port 8080)
│   │   ├── cmd/api/main.go
│   │   ├── internal/
│   │   │   ├── config/
│   │   │   ├── handler/http/
│   │   │   ├── middleware/
│   │   │   ├── service/
│   │   │   ├── repository/
│   │   │   ├── domain/
│   │   │   └── email/
│   │   ├── migrations/
│   │   ├── tests/integration/
│   │   ├── Dockerfile
│   │   ├── Makefile
│   │   └── go.mod
│   │
│   ├── meeting/                           # Meeting lifecycle & LiveKit bridge (Port 8081)
│   │   ├── cmd/meeting/main.go
│   │   ├── internal/
│   │   │   ├── config/
│   │   │   ├── handler/http/
│   │   │   ├── middleware/
│   │   │   ├── service/
│   │   │   ├── repository/
│   │   │   ├── domain/
│   │   │   ├── livekit/
│   │   │   ├── lifecycle/
│   │   │   └── authorization/
│   │   ├── migrations/
│   │   ├── tests/integration/
│   │   ├── Dockerfile
│   │   ├── Makefile
│   │   └── go.mod
│   │
│   └── realtime/                          # WebSocket chat & presence service (Port 8082)
│       ├── cmd/realtime/main.go
│       ├── internal/
│       │   ├── config/
│       │   ├── transport/websocket/
│       │   ├── handler/
│       │   ├── service/
│       │   ├── domain/
│       │   ├── hub/
│       │   ├── presence/
│       │   ├── chat/
│       │   └── pubsub/
│       ├── tests/
│       ├── Dockerfile
│       ├── Makefile
│       └── go.mod
│
├── packages/contracts/                    # Cross-service shared contracts
│   ├── openapi/
│   ├── proto/
│   ├── events/
│   └── schemas/
│
├── infrastructure/                        # Docker, reverse proxy, monitoring definitions
│   ├── docker/
│   ├── monitoring/
│   │   ├── prometheus/
│   │   └── grafana/
│   └── reverse-proxy/
│
├── docs/                                  # Architecture, ADRs, and API docs
│   ├── architecture/
│   ├── decisions/
│   ├── api/
│   └── runbooks/
│
├── scripts/                               # Development helper scripts
├── .github/workflows/ci.yml               # Automated CI pipeline
├── docker-compose.yml                     # Local PostgreSQL and Redis
├── Makefile                               # Root developer orchestration
├── .gitignore
├── .env.example                           # Canonical environment template
└── README.md
```

---

## 3. Prerequisites

Ensure the following tools are installed on your machine:

- **Go**: `1.24+`
- **Node.js**: `v20+` or `v22+` (v22 recommended)
- **npm**: `v10+`
- **Docker & Docker Compose**: For local PostgreSQL and Redis

---

## 4. Initial Setup Instructions

1. **Clone and enter the repository**:
   ```bash
   git clone https://github.com/skxm03/Circle.git kizuna
   cd kizuna
   ```

2. **Configure environment variables**:
   ```bash
   cp .env.example .env
   ```

3. **Install frontend dependencies**:
   ```bash
   npm --prefix apps/web install
   ```

4. **Verify environment setup**:
   ```bash
   ./scripts/dev.sh
   ```

---

## 5. Environment Configuration

The root `.env.example` defines all required runtime configuration variables:

```env
APP_ENV=development

# PostgreSQL
POSTGRES_HOST=localhost
POSTGRES_PORT=5432
POSTGRES_USER=kizuna
POSTGRES_PASSWORD=change_me
POSTGRES_DB=kizuna
POSTGRES_SSLMODE=disable

# Redis
REDIS_HOST=localhost
REDIS_PORT=6379
REDIS_PASSWORD=

# Services Ports
API_PORT=8080
MEETING_PORT=8081
REALTIME_PORT=8082

# LiveKit Cloud
LIVEKIT_URL=
LIVEKIT_API_KEY=
LIVEKIT_API_SECRET=

# Authentication & Google OAuth
JWT_SECRET=dev-insecure-jwt-secret-replace-in-production-32-bytes
GOOGLE_CLIENT_ID=
GOOGLE_CLIENT_SECRET=
GOOGLE_REDIRECT_URI=http://localhost:8080/api/v1/auth/google/callback
ALLOWED_ORIGIN=http://localhost:5173
FRONTEND_URL=http://localhost:5173
```

---

## 6. Starting PostgreSQL and Redis

Start local PostgreSQL and Redis containers with persistent volumes:

```bash
make dev-infra
```

To stop infrastructure containers:
```bash
make stop-infra
```

---

## 7. Running Backend Services

Each service can be run locally on the host machine:

### API Service (Port 8080)
```bash
make dev-api
# Alternatively:
cd services/api && go run ./cmd/api
```

Verify status:
```bash
curl http://localhost:8080/health
curl http://localhost:8080/ready
```

### Meeting Service (Port 8081)
```bash
make dev-meeting
# Alternatively:
cd services/meeting && go run ./cmd/meeting
```

Verify status:
```bash
curl http://localhost:8081/health
curl http://localhost:8081/ready
```

### Realtime Service (Port 8082)
```bash
make dev-realtime
# Alternatively:
cd services/realtime && go run ./cmd/realtime
```

Verify status:
```bash
curl http://localhost:8082/health
curl http://localhost:8082/ready
```

---

## 8. Running the Frontend

Start the Vite development server:

```bash
make dev-web
# Alternatively:
cd apps/web && npm run dev
```

Open `http://localhost:3000` in your browser.

---

## 9. Running Tests and Quality Checks

Run test suites across all backend services:
```bash
make test
```

Run ESLint on frontend and `go vet` across all services:
```bash
make lint
```

Build all backend binaries and production frontend bundle:
```bash
make build
```

Clean build artifacts:
```bash
make clean
```

---

## 10. Available Make Commands

| Command | Purpose |
|---|---|
| `make help` | Displays list of all available commands |
| `make dev-infra` | Launches PostgreSQL and Redis via Docker Compose |
| `make stop-infra` | Shuts down Docker Compose services |
| `make dev-api` | Runs the API service on `:8080` |
| `make dev-meeting` | Runs the Meeting service on `:8081` |
| `make dev-realtime` | Runs the Realtime service on `:8082` |
| `make dev-web` | Starts the React Vite development server on `:3000` |
| `make test` | Executes unit and integration test suites with race detector |
| `make lint` | Validates frontend and backend code style and correctness |
| `make build` | Compiles frontend and all Go backend binaries |
| `make clean` | Removes compiled binaries and build caches |


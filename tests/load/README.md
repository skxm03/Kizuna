# Kizuna Load Testing (10, 25, and 40 Participants)

This suite tests Kizuna's full backend stack (`nginx` + `api` + `meeting` + `realtime` + `postgres` + `redis`) at **10, 25, and 40 concurrent participants** inside a single active meeting room using `k6/websockets`.

## Prerequisites

1. Start the full backend stack:
   ```bash
   docker compose up -d --build
   ```
2. Ensure `k6` (`>= v0.50` / `v1+` / `v2+`) is installed.

## Running the Load Suite

```bash
make test-load
```

Or run a single tier directly:

```bash
VUS=40 SESSION_MS=12000 BASE_URL=http://localhost:8000 k6 run tests/load/meeting-load.js
```

## Pass/Fail SLO Thresholds (ADR 0007)

`k6` exits with code `99` if any threshold fails:

- `http_req_failed`: `< 1%`
- `join_duration_ms`: `p(95) < 500ms`
- `ws_auth_failure_rate`: `0%`
- `chat_fanout_latency_ms`: `p(95) < 300ms`
- `chat_seq_gap_count`: `0`
- `chat_messages_delivered`: `> 0`

## Observed Local Docker Baseline (`make test-load`)

| Concurrent VUs | Join p95 (`<500ms`) | WS Connect p95 | Chat Fanout p95 (`<300ms`) | Messages Delivered | Seq Gaps | HTTP / WS Auth Errors |
|---|---|---|---|---|---|---|
| **10** | `22.46ms` | `3.07ms` | `6ms` | `700` | `0` | `0%` / `0%` |
| **25** | `35.36ms` | `4.61ms` | `8ms` | `4,375` | `0` | `0%` / `0%` |
| **40** | `47.56ms` | `3.07ms` | `11ms` | `8,000` | `0` | `0%` / `0%` |

## Optional Manual LiveKit Cloud SFU Media Runbook

LiveKit Cloud is an external managed SFU (`docs/architecture/overview.md` §4) and is excluded from automated local load runs to avoid consuming paid Cloud quotas. To benchmark WebRTC media tracks directly against LiveKit Cloud, install the [LiveKit CLI (`lk`)](https://docs.livekit.io/home/cli/cli-setup/) and run:

```bash
lk load-test \
  --url "$LIVEKIT_URL" \
  --api-key "$LIVEKIT_API_KEY" \
  --api-secret "$LIVEKIT_API_SECRET" \
  --room kizuna-sfu-bench \
  --video-publishers 4 \
  --audio-publishers 10 \
  --subscribers 40 \
  --duration 1m
```

# PulseWatch

Self-hosted HTTP uptime monitoring, incident tracking, webhook alerting, and public status pages built as a single Go service backed by PostgreSQL.

## Features

- **HTTP/HTTPS Probes:** Configurable check interval, timeout, expected status code, and consecutive failure threshold before opening an incident.
- **Worker Pool & Deduplicating Scheduler:** Bounded concurrent workers with an in-flight map so slow endpoints never queue duplicate checks.
- **Transactional Incident Lifecycle:** Check results, state transitions (`unknown` / `up` / `down`), and incident open/resolve records are committed atomically with `SELECT ... FOR UPDATE`.
- **SSRF Protection:** Shared `netguard` helper validates `http`/`https` schemes, blocks private/loopback/link-local IPs at dial time and on redirects, and applies to both monitor targets and webhook URLs.
- **Resilient Webhooks:** Asynchronous `POST` notifications bounded by a concurrency semaphore, detached from probe shutdown context (`context.WithoutCancel`), with exponential backoff retries on network errors, `429`, and `5xx`.
- **JWT Auth & Ownership Isolation:** Registration, login, bcrypt password hashing, HS256 JWT tokens, and strict per-user scoping on all monitor endpoints.
- **Embedded Web UI:** Minimal HTML/CSS/Vanilla JS dashboard (`/`) and public status page (`/status/{slug}`) compiled directly into the binary via `//go:embed` with zero Node.js build step.
- **OpenAPI Spec:** Machine-readable OpenAPI 3.0.3 document served at `/openapi.yaml`.

## Architecture

```mermaid
flowchart LR
    Client["Browser / API Client"] -->|"HTTP + JWT"| API["HTTP API & Embedded UI"]
    API --> Store["PostgreSQL (pgxpool + migrations)"]
    Scheduler["Scheduler"] -->|"ListDueMonitors"| Store
    Scheduler -->|"TryEnqueue (dedup)"| Pool["Worker Pool"]
    Pool -->|"HTTP GET (netguard SSRF)"| Target["Monitored Endpoints"]
    Pool -->|"RecordCheckResult tx"| Store
    Pool -->|"EventOpened / EventResolved"| Notifier["Webhook Notifier (semaphore + retries)"]
    Notifier -->|"HTTP POST (netguard SSRF)"| Webhook["Webhook Receivers"]
```

## Quick Start

### Docker Compose (recommended)

No manual `.env` file is required—sane defaults are built into `docker-compose.yml`:

```bash
docker compose up --build
```

Open:
- Dashboard: `http://localhost:8080/`
- Public status page: `http://localhost:8080/status/<your-slug>`
- Health check: `http://localhost:8080/healthz`
- OpenAPI spec: `http://localhost:8080/openapi.yaml`

To stop the stack:

```bash
docker compose down
```

### Local Development (without Docker for the app)

Ensure PostgreSQL is running and copy `.env.example` or export the variables below:

```bash
export DATABASE_URL="postgres://pulsewatch:pulsewatch@localhost:5432/pulsewatch?sslmode=disable"
export JWT_SECRET="change-me-to-a-long-random-secret"
go run ./cmd/pulsewatch
```

Embedded SQL migrations run automatically on startup using a PostgreSQL advisory lock so concurrent starts stay safe.

## Configuration

| Variable | Default | Description |
| --- | --- | --- |
| `HTTP_ADDR` | `:8080` | TCP address for the HTTP server |
| `DATABASE_URL` | *(required)* | PostgreSQL connection string |
| `JWT_SECRET` | *(required, >= 16 bytes)* | HMAC-SHA256 signing secret for JWT tokens |
| `WORKER_COUNT` | `8` | Number of concurrent check worker goroutines |
| `SCHEDULER_TICK` | `2s` | Polling interval for due monitors |
| `ALLOW_PRIVATE_IPS` | `false` | Allow probing private/loopback IPs (for local testing only) |
| `NOTIFY_CONCURRENCY` | `10` | Maximum simultaneous outgoing webhook deliveries |

## API Overview

Full specification is available at `GET /openapi.yaml`.

| Method | Path | Auth | Description |
| --- | --- | --- | --- |
| `GET` | `/healthz` | No | Liveness & database connectivity check |
| `GET` | `/openapi.yaml` | No | Embedded OpenAPI 3.0.3 YAML spec |
| `POST` | `/api/v1/auth/register` | No | Register a user and receive a JWT |
| `POST` | `/api/v1/auth/login` | No | Authenticate and receive a JWT |
| `GET` | `/api/v1/auth/me` | Bearer JWT | Get current authenticated user profile |
| `GET` | `/api/v1/monitors` | Bearer JWT | List user's monitors with 24h uptime & last latency |
| `POST` | `/api/v1/monitors` | Bearer JWT | Create a monitor (SSRF-validated URL & webhook) |
| `GET` | `/api/v1/monitors/{id}` | Bearer JWT | Get monitor details including avg/p95 24h latency |
| `PATCH` | `/api/v1/monitors/{id}` | Bearer JWT | Update monitor settings or pause/resume |
| `DELETE` | `/api/v1/monitors/{id}` | Bearer JWT | Delete a monitor and its history |
| `GET` | `/api/v1/monitors/{id}/checks` | Bearer JWT | List recent check results (`?limit=50`, max `200`) |
| `GET` | `/api/v1/monitors/{id}/incidents` | Bearer JWT | List monitor incidents (`?limit=20`, max `100`) |
| `GET` | `/api/v1/public/status/{slug}` | No | Public status page payload (never exposes `webhook_url`) |

## Testing & Linting

```bash
go build ./...
go vet ./...
go test -race -v ./...
golangci-lint run ./...
```

The project uses `golangci-lint` v2 (see `.golangci.yml`). GitHub Actions CI runs `go vet`, `go test -race`, `golangci-lint` v2, and `docker build -t pulsewatch:ci .` on every push and pull request to `main`.

## Roadmap (v2)

- Redis caching for public status pages and rate limiting
- Prometheus `/metrics` endpoint (probe latency histograms, active incidents, queue depth)
- Additional notification channels (Telegram, Slack, email)
- Integration tests against a real PostgreSQL instance using `testcontainers-go`

# go-log-manager

High-throughput log ingestion and search backend written in Go and PostgreSQL 19, accompanied by a k6 load testing and query diagnostics suite.

## Overview

- **Asynchronous batch ingestion:** `POST /api/v1/logs` validates batches and enqueues them atomically into an in-memory bounded queue (`429 Too Many Requests` backpressure when full). Background workers flush batches to PostgreSQL using `pgxpool.CopyFrom`.
- **Search and keyset pagination:** `GET /api/v1/logs` supports filtering by `service`, `level`, `from`/`to` time window, and PostgreSQL full-text search (`websearch_to_tsquery('simple', ...)`), ordered by `(timestamp DESC, id DESC)` with opaque composite cursor pagination.
- **Database design:** Native `uuidv7()` primary keys, stored generated `tsvector` column with GIN index, and composite B-Tree indexes aligned with `(timestamp DESC, id DESC)` and `(service, level, timestamp DESC, id DESC)`.

## Structure

```text
.
├── compose.yml              # PostgreSQL 19 container configuration
├── Makefile                 # Build, seed, k6, and EXPLAIN targets
├── backend/
│   ├── cmd/
│   │   ├── api/             # HTTP server entrypoint
│   │   └── seed/            # Synthetic data seeder (pgx COPY)
│   ├── internal/
│   │   ├── config/          # Environment configuration
│   │   ├── domain/          # Log models, validation, composite cursor
│   │   ├── ingest/          # Bounded batch queue and worker pool
│   │   ├── storage/         # pgxpool repository (COPY + Search)
│   │   └── transport/http/  # HTTP handlers and routing
│   └── migrations/          # SQL schema and index definitions
└── loadtest/
    ├── explain.sql          # EXPLAIN (ANALYZE, BUFFERS) and index stats
    └── k6/                  # ingest.js, search.js, mixed.js
```

## Prerequisites

- Go 1.27+
- Docker with `docker compose`
- [k6](https://k6.io/) (for load tests)

## Setup and Run

1. Start PostgreSQL:
   ```bash
   docker compose up -d
   ```

2. Apply migrations:
   ```bash
   docker compose exec -T db psql -U admin -d go_log_manager < backend/migrations/001_create_logs.sql
   docker compose exec -T db psql -U admin -d go_log_manager < backend/migrations/002_create_indexes.sql
   ```

3. Configure environment variables in `backend/.env` (see `backend/.env.example`):
   ```env
   DATABASE_URL=postgres://admin:admin@localhost:5432/go_log_manager?sslmode=disable
   PORT=3000
   DB_MAX_OPEN_CONNS=25
   DB_MAX_IDLE_CONNS=25
   DB_CONN_MAX_LIFETIME=5m
   ```

4. Build and run:
   ```bash
   make build-prod
   set -a && source backend/.env && set +a && ./bin/api
   ```
   For debug builds (no optimizations/inlining):
   ```bash
   make build-debug
   ```

## HTTP API

### `GET /health`
Returns `200 OK`.

### `POST /api/v1/logs`
Ingests a JSON array of log entries (max body size: 1 MiB, unknown fields rejected).

Request body:
```json
[
  {
    "timestamp": "2026-12-01T12:00:00Z",
    "level": "ERROR",
    "service": "billing",
    "message": "timeout connecting to stripe",
    "metadata": { "retries": 3 }
  }
]
```

- `level`: `DEBUG`, `INFO`, `WARN`, `ERROR`, or `FATAL`
- `timestamp`: optional RFC3339 (defaults to UTC now)
- `metadata`: optional JSON object (defaults to `{}`)

Responses:
- `202 Accepted` — batch enqueued
- `400 Bad Request` — invalid JSON or field validation error
- `429 Too Many Requests` — ingest queue full (atomic rejection; no partial batch enqueued)
- `503 Service Unavailable` — server shutting down

### `GET /api/v1/logs`
Searches logs ordered by `timestamp DESC, id DESC`.

Query parameters:
- `service` — exact service name
- `level` — log level (`DEBUG`, `INFO`, `WARN`, `ERROR`, `FATAL`)
- `q` — full-text search query (`websearch_to_tsquery`)
- `from`, `to` — RFC3339 timestamp bounds
- `cursor` — opaque `next_cursor` returned by the previous page
- `limit` — page size (`1`–`200`, default `50`)

Responses:
- `200 OK` — `{ "logs": [...], "next_cursor": "...", "has_more": true }`
- `400 Bad Request` — invalid query parameter
- `504 Gateway Timeout` — search exceeded the 5s query timeout

## Load Testing and Diagnostics

Seed synthetic logs directly into PostgreSQL via `COPY` (default: `200000` rows across 7 days):
```bash
make seed
make seed SEED_COUNT=500000 SEED_BATCH=10000 SEED_DAYS=7
```

Run k6 scenarios (override target with `BASE_URL=...`):
```bash
make loadtest-ingest   # Batch ingestion ramp-up; tracks 202 vs 429 vs 5xx
make loadtest-search   # Cursor pagination, FTS, and combined filters
make loadtest-mixed    # Concurrent ingestion + search scenarios
```

Inspect PostgreSQL execution plans, table/index sizes, and index usage:
```bash
make db-explain
```

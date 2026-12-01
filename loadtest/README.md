# Load Test & Diagnostics Suite

Suite de stress test (k6), seed de volume em Go (`pgx.CopyFrom`) e diagnóstico de planos de execução no PostgreSQL para o `go-log-manager`.

## Pré-requisitos

- PostgreSQL rodando (`docker compose up -d`) com as migrations aplicadas.
- API Go rodando em `http://localhost:3000` (ou informe `BASE_URL=...`).
- [k6](https://k6.io/) instalado (`k6 version`).

## 1. Popular o banco (Seed)

Insere logs sintéticos usando `COPY` via `pgx/v5` (por padrão `200000` registros em lotes de `5000`, distribuídos nos últimos 7 dias):

```bash
make seed
# ou customizado:
make seed SEED_COUNT=500000 SEED_BATCH=10000 SEED_DAYS=7
# ou diretamente:
cd backend && go run ./cmd/seed -count 200000 -batch 5000 -days 7
```

O utilitário lê `DATABASE_URL` do ambiente (ou `backend/.env`), com fallback para o banco padrão do `compose.yml`.

## 2. Testes de carga (k6)

### Ingestão (`POST /api/v1/logs`)
Envia lotes de 50 a 200 logs por request com ramp-up de VUs. Separa métricas de `202 Accepted`, `429 Too Many Requests` (backpressure da fila do `Ingestor`) e erros `5xx`:

```bash
make loadtest-ingest
# customizando URL ou tamanho do lote:
BASE_URL=http://localhost:3000 MIN_BATCH=100 MAX_BATCH=200 k6 run loadtest/k6/ingest.js
```

### Busca (`GET /api/v1/logs`)
Mistura paginação sequencial por cursor (`limit=50`, 3–5 páginas), Full-Text Search (`q=...`) e filtros combinados (`service` + `level` + `from`/`to`):

```bash
make loadtest-search
```

### Carga mista (Ingestão + Busca concorrentes)
Executa 4 cenários simultâneos (`ingest_writers`, `search_pagination`, `search_fts`, `search_combined`) para expor contenção de pool (`DB_MAX_OPEN_CONNS`), I/O, autovacuum e índices GIN:

```bash
make loadtest-mixed
```

## 3. Diagnóstico de índices no PostgreSQL

Executa `EXPLAIN (ANALYZE, BUFFERS)` nas principais queries do `LogRepository.Search`, além do tamanho da tabela/índices e estatísticas de `pg_stat_user_indexes`:

```bash
make db-explain
# ou diretamente:
docker compose exec -T db psql -U admin -d go_log_manager < loadtest/explain.sql
```

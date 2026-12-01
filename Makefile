BASE_URL ?= http://localhost:3000
SEED_COUNT ?= 200000
SEED_BATCH ?= 5000
SEED_DAYS ?= 7
DB_SERVICE ?= db
DB_USER ?= admin
DB_NAME ?= go_log_manager
BIN_DIR ?= bin

.PHONY: help build-debug build-prod clean seed loadtest-ingest loadtest-search loadtest-mixed db-explain

help:
	@echo "Available targets:"
	@echo "  make build-debug       Compile backend (api + seed) with debug symbols (-gcflags='all=-N -l')"
	@echo "  make build-prod        Compile optimized static backend binaries (CGO_ENABLED=0, -trimpath, -s -w)"
	@echo "  make clean             Remove compiled binaries ($(BIN_DIR)/)"
	@echo "  make seed              Populate logs table (SEED_COUNT=$(SEED_COUNT), SEED_BATCH=$(SEED_BATCH))"
	@echo "  make loadtest-ingest   Run k6 ingest stress test against $(BASE_URL)"
	@echo "  make loadtest-search   Run k6 search stress test against $(BASE_URL)"
	@echo "  make loadtest-mixed    Run k6 concurrent ingest + search test against $(BASE_URL)"
	@echo "  make db-explain        Run EXPLAIN (ANALYZE, BUFFERS) & index stats via docker compose"

build-debug:
	mkdir -p $(BIN_DIR)
	cd backend && go build -gcflags="all=-N -l" -o ../$(BIN_DIR)/api-debug ./cmd/api
	cd backend && go build -gcflags="all=-N -l" -o ../$(BIN_DIR)/seed-debug ./cmd/seed

build-prod:
	mkdir -p $(BIN_DIR)
	cd backend && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../$(BIN_DIR)/api ./cmd/api
	cd backend && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../$(BIN_DIR)/seed ./cmd/seed

clean:
	rm -rf $(BIN_DIR)

seed:
	cd backend && go run ./cmd/seed -count $(SEED_COUNT) -batch $(SEED_BATCH) -days $(SEED_DAYS)

loadtest-ingest:
	BASE_URL=$(BASE_URL) k6 run loadtest/k6/ingest.js

loadtest-search:
	BASE_URL=$(BASE_URL) k6 run loadtest/k6/search.js

loadtest-mixed:
	BASE_URL=$(BASE_URL) k6 run loadtest/k6/mixed.js

db-explain:
	docker compose exec -T $(DB_SERVICE) psql -U $(DB_USER) -d $(DB_NAME) < loadtest/explain.sql

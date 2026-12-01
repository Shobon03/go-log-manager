package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"
)

const defaultDBURL = "postgres://admin:admin@localhost:5432/go_log_manager?sslmode=disable"

var services = []string{
	"api-gateway",
	"billing",
	"auth-service",
	"order-service",
	"payment-service",
	"worker",
	"notification-service",
}

// Weighted distribution of log levels (more INFO/DEBUG, fewer WARN/ERROR).
var levelWeights = []struct {
	level  string
	weight int
}{
	{"DEBUG", 20},
	{"INFO", 55},
	{"WARN", 15},
	{"ERROR", 10},
}

var messagesByLevel = map[string][]string{
	"DEBUG": {
		"cache miss for session key in redis cluster",
		"cache hit for user profile lookup",
		"sql query prepared and dispatched to replica",
		"jwt token parsed and claims validated",
		"rate limiter token bucket checked",
		"webhook payload deserialized successfully",
		"feature flag evaluated for tenant",
		"http keep-alive connection reused from pool",
	},
	"INFO": {
		"request received on public endpoint",
		"order created and queued for fulfillment",
		"payment intent confirmed via stripe webhook",
		"user authentication succeeded with refresh token",
		"background job completed within sla",
		"invoice generated and dispatched to customer",
		"cache miss triggered upstream fetch and warm-up",
		"health check passed for downstream dependencies",
	},
	"WARN": {
		"high latency detected connecting to stripe api",
		"retry attempt scheduled after transient upstream timeout",
		"cache miss spike observed on hot partition",
		"database connection pool utilization above 80 percent",
		"slow query threshold exceeded on orders lookup",
		"rate limit approaching threshold for api client",
		"circuit breaker half-open probing payment gateway",
		"message redelivery triggered by worker visibility timeout",
	},
	"ERROR": {
		"timeout connecting to stripe payment gateway",
		"connection refused while dialing postgres replica",
		"deadlock detected during concurrent inventory update",
		"failed to charge customer card: stripe timeout",
		"connection refused by auth-service grpc endpoint",
		"deadlock aborted transaction on billing ledger",
		"unhandled panic recovered in http request handler",
		"cache miss fallback failed: upstream connection refused",
	},
}

var httpMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}
var paths = []string{
	"/api/v1/orders",
	"/api/v1/payments",
	"/api/v1/auth/login",
	"/api/v1/billing/invoices",
	"/api/v1/users/profile",
	"/api/v1/webhooks/stripe",
}
var regions = []string{"sa-east-1", "us-east-1", "eu-west-1"}
var errorCodes = []string{"ETIMEDOUT", "ECONNREFUSED", "DEADLOCK_DETECTED", "UPSTREAM_502", "RATE_LIMITED"}

type seedRow struct {
	timestamp time.Time
	level     string
	service   string
	message   string
	metadata  []byte
}

func pickLevel(rng *rand.Rand) string {
	n := rng.IntN(100)
	acc := 0
	for _, lw := range levelWeights {
		acc += lw.weight
		if n < acc {
			return lw.level
		}
	}
	return "INFO"
}

func buildMetadata(rng *rand.Rand, service, level string) []byte {
	meta := map[string]any{
		"request_id": fmt.Sprintf("req-%08x%08x", rng.Uint32(), rng.Uint32()),
		"region":     regions[rng.IntN(len(regions))],
		"latency_ms": rng.IntN(450) + 2,
	}

	switch service {
	case "api-gateway":
		meta["method"] = httpMethods[rng.IntN(len(httpMethods))]
		meta["path"] = paths[rng.IntN(len(paths))]
		if level == "ERROR" {
			meta["status"] = 500 + rng.IntN(4)
		} else if level == "WARN" {
			meta["status"] = 429
		} else {
			meta["status"] = 200
		}
	case "billing", "payment-service":
		meta["provider"] = "stripe"
		meta["amount_cents"] = (rng.IntN(500) + 1) * 100
		meta["currency"] = "BRL"
		if level == "ERROR" || level == "WARN" {
			meta["retries"] = rng.IntN(4) + 1
			meta["error_code"] = errorCodes[rng.IntN(len(errorCodes))]
		}
	case "auth-service":
		meta["user_id"] = fmt.Sprintf("usr_%d", rng.IntN(50_000)+1)
		meta["mfa"] = rng.IntN(3) == 0
	case "order-service":
		meta["order_id"] = fmt.Sprintf("ord_%d", rng.IntN(200_000)+1)
		meta["items"] = rng.IntN(8) + 1
	case "worker", "notification-service":
		meta["job_id"] = fmt.Sprintf("job_%d", rng.IntN(500_000)+1)
		meta["attempt"] = rng.IntN(3) + 1
		meta["queue"] = "default"
	}

	b, err := json.Marshal(meta)
	if err != nil {
		return []byte("{}")
	}
	return b
}

func generateBatch(rng *rand.Rand, n int, now time.Time, window time.Duration) []seedRow {
	rows := make([]seedRow, n)
	windowNs := int64(window)

	for i := range n {
		level := pickLevel(rng)
		service := services[rng.IntN(len(services))]
		msgs := messagesByLevel[level]
		msg := msgs[rng.IntN(len(msgs))]
		offset := time.Duration(rng.Int64N(windowNs))
		ts := now.Add(-offset).UTC()

		rows[i] = seedRow{
			timestamp: ts,
			level:     level,
			service:   service,
			message:   msg,
			metadata:  buildMetadata(rng, service, level),
		}
	}

	return rows
}

func main() {
	_ = godotenv.Load()

	var (
		count     int
		batchSize int
		days      int
		dbURL     string
	)

	flag.IntVar(&count, "count", 200_000, "Total number of synthetic logs to insert")
	flag.IntVar(&batchSize, "batch", 5_000, "Number of rows per COPY batch")
	flag.IntVar(&days, "days", 7, "Spread timestamps across the last N days")
	flag.StringVar(&dbURL, "db", "", "PostgreSQL connection URL (defaults to DATABASE_URL env or local compose DB)")
	flag.Parse()

	if count <= 0 {
		log.Fatalf("invalid -count %d: must be > 0", count)
	}
	if batchSize <= 0 {
		log.Fatalf("invalid -batch %d: must be > 0", batchSize)
	}
	if days <= 0 {
		log.Fatalf("invalid -days %d: must be > 0", days)
	}

	if dbURL == "" {
		dbURL = os.Getenv("DATABASE_URL")
	}
	if dbURL == "" {
		dbURL = defaultDBURL
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		log.Fatalf("failed to connect to postgres: %v", err)
	}
	defer conn.Close(ctx)

	rng := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 0x9e3779b97f4a7c15))
	now := time.Now().UTC()
	window := time.Duration(days) * 24 * time.Hour

	columns := []string{"timestamp", "level", "service", "message", "metadata"}

	start := time.Now()
	inserted := 0

	log.Printf("seeding %d logs (batch=%d, window=%dd)...", count, batchSize, days)

	for inserted < count {
		n := min(batchSize, count-inserted)
		rows := generateBatch(rng, n, now, window)

		copied, err := conn.CopyFrom(
			ctx,
			pgx.Identifier{"logs"},
			columns,
			pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) {
				r := rows[i]
				return []any{r.timestamp, r.level, r.service, r.message, r.metadata}, nil
			}),
		)
		if err != nil {
			log.Fatalf("COPY failed at row %d: %v", inserted, err)
		}

		inserted += int(copied)
		if inserted%(batchSize*5) == 0 || inserted == count {
			elapsed := time.Since(start)
			rate := float64(inserted) / elapsed.Seconds()
			log.Printf("progress: %d/%d (%.1f%%) — %.0f rows/s",
				inserted, count, float64(inserted)*100/float64(count), rate)
		}
	}

	if _, err := conn.Exec(ctx, "ANALYZE logs"); err != nil {
		log.Printf("warning: ANALYZE logs failed: %v", err)
	}

	elapsed := time.Since(start)
	log.Printf("done: inserted %d logs in %s (%.0f rows/s)",
		inserted, elapsed.Round(time.Millisecond), float64(inserted)/elapsed.Seconds())
}

package storage

import (
	"context"
	"fmt"
	"go-log-manager/internal/config"
	"go-log-manager/internal/domain"
	"strings"
	"time"
	"uuid"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
)

func NewDB(ctx context.Context, cfg config.Config) (*sqlx.DB, error) {
	db, err := sqlx.ConnectContext(ctx, "pgx", cfg.DBUrl)
	if err != nil {
		return &sqlx.DB{}, err
	}

	db.SetMaxOpenConns(cfg.DBMaxOpenConns)
	db.SetMaxIdleConns(cfg.DBMaxIdleConns)
	db.SetConnMaxLifetime(cfg.DBConnMaxLifetime)
	db.SetConnMaxIdleTime(2 * time.Minute)

	return db, nil
}

type LogRepository struct {
	db *sqlx.DB
}

func NewLogRepository(db *sqlx.DB) *LogRepository {
	return &LogRepository{
		db: db,
	}
}

func (r *LogRepository) BatchInsert(ctx context.Context, logs []domain.LogEntry) error {
	if len(logs) == 0 {
		return nil
	}

	query := `INSERT INTO logs (
			timestamp,
			level,
			service,
			message,
			metadata
		) VALUES (
			:timestamp,
			:level,
			:service,
			:message,
			:metadata
		)`
	_, err := r.db.NamedExecContext(ctx, query, logs)
	if err != nil {
		return fmt.Errorf("batch insert logs: %w", err)
	}

	return nil
}

func (r *LogRepository) Search(ctx context.Context, filter domain.SearchFilter) (domain.SearchResult, error) {
	logs := []domain.LogEntry{}

	conditions := []string{}
	args := []any{}

	if filter.Service != "" {
		conditions = append(conditions, "service = ?")
		args = append(args, filter.Service)
	}

	if filter.Level != "" {
		conditions = append(conditions, "level = ?")
		args = append(args, filter.Level)
	}

	if filter.Query != "" {
		conditions = append(conditions, "message_tsv @@ websearch_to_tsquery('simple', ?)")
		args = append(args, filter.Query)
	}

	if filter.From != nil {
		conditions = append(conditions, "timestamp >= ?")
		args = append(args, filter.From)
	}

	if filter.To != nil {
		conditions = append(conditions, "timestamp <= ?")
		args = append(args, filter.To)
	}

	if filter.Cursor != uuid.Nil() {
		conditions = append(conditions, "id < ?")
		args = append(args, filter.Cursor)
	}

	query := `SELECT id, timestamp, ingested_at, level, service, message, metadata FROM logs`

	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}

	query += " ORDER BY id DESC LIMIT ?"
	args = append(args, filter.Limit+1)

	query = r.db.Rebind(query)

	err := r.db.SelectContext(ctx, &logs, query, args...)
	if err != nil {
		return domain.SearchResult{}, fmt.Errorf("search logs: %w", err)
	}

	hasMore := false
	var nextCursor string
	if len(logs) > filter.Limit {
		hasMore = true
		logs = logs[:filter.Limit]
		nextCursor = logs[len(logs)-1].ID.String()
	}

	if logs == nil {
		logs = []domain.LogEntry{}
	}

	return domain.SearchResult{
		Logs:       logs,
		HasMore:    hasMore,
		NextCursor: nextCursor,
	}, nil
}

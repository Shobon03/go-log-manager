package storage

import (
	"context"
	"fmt"
	"go-log-manager/internal/config"
	"go-log-manager/internal/domain"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func NewDB(ctx context.Context, cfg config.Config) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.DBUrl)
	if err != nil {
		return nil, fmt.Errorf("parse db config: %w", err)
	}

	poolCfg.MaxConns = int32(cfg.DBMaxOpenConns)
	poolCfg.MinConns = int32(min(cfg.DBMaxIdleConns, cfg.DBMaxOpenConns))
	poolCfg.MaxConnLifetime = cfg.DBConnMaxLifetime
	poolCfg.MaxConnIdleTime = 2 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping db: %w", err)
	}

	return pool, nil
}

type LogRepository struct {
	pool *pgxpool.Pool
}

func NewLogRepository(pool *pgxpool.Pool) *LogRepository {
	return &LogRepository{
		pool: pool,
	}
}

var copyColumns = []string{"timestamp", "level", "service", "message", "metadata"}

type logCopySource struct {
	logs []domain.LogEntry
	idx  int
	row  []any
}

func (s *logCopySource) Next() bool {
	s.idx++
	return s.idx < len(s.logs)
}

func (s *logCopySource) Values() ([]any, error) {
	l := s.logs[s.idx]
	s.row[0] = l.Timestamp
	s.row[1] = string(l.Level)
	s.row[2] = l.Service
	s.row[3] = l.Message
	s.row[4] = []byte(l.Metadata)

	return s.row, nil
}

func (s *logCopySource) Err() error { return nil }

func (r *LogRepository) BatchInsert(ctx context.Context, logs []domain.LogEntry) error {
	if len(logs) == 0 {
		return nil
	}

	src := &logCopySource{
		logs: logs,
		idx:  -1,
		row:  make([]any, 5),
	}

	_, err := r.pool.CopyFrom(ctx, pgx.Identifier{"logs"}, copyColumns, src)
	if err != nil {
		return fmt.Errorf("copy insert logs: %w", err)
	}

	return nil
}

func (r *LogRepository) Search(ctx context.Context, filter domain.SearchFilter) (domain.SearchResult, error) {
	conditions := make([]string, 0, 6)
	args := make([]any, 0, 7)

	addCond := func(expr string, val any) {
		args = append(args, val)
		conditions = append(conditions, expr+"$"+strconv.Itoa(len(args)))
	}

	if filter.Service != "" {
		addCond("service = ", filter.Service)
	}

	if filter.Level != "" {
		addCond("level = ", string(filter.Level))
	}

	if filter.Query != "" {
		args = append(args, filter.Query)
		conditions = append(conditions, "message_tsv @@ websearch_to_tsquery('simple', $"+strconv.Itoa(len(args))+")")
	}

	if filter.From != nil {
		addCond("timestamp >= ", *filter.From)
	}

	if filter.To != nil {
		addCond("timestamp <= ", *filter.To)
	}

	if filter.Cursor != nil {
		args = append(args, filter.Cursor.Timestamp, filter.Cursor.ID)
		conditions = append(conditions, "(timestamp, id) < ($"+strconv.Itoa(len(args)-1)+", $"+strconv.Itoa(len(args))+")")
	}

	var b strings.Builder
	b.Grow(192)
	b.WriteString("SELECT id, timestamp, ingested_at, level, service, message, metadata FROM logs")

	if len(conditions) > 0 {
		b.WriteString(" WHERE ")
		b.WriteString(strings.Join(conditions, " AND "))
	}

	args = append(args, filter.Limit+1)
	b.WriteString(" ORDER BY id DESC LIMIT $")
	b.WriteString(strconv.Itoa(len(args)))

	rows, err := r.pool.Query(ctx, b.String(), args...)
	if err != nil {
		return domain.SearchResult{}, fmt.Errorf("search logs: %w", err)
	}

	defer rows.Close()

	logs := make([]domain.LogEntry, 0, filter.Limit+1)

	for rows.Next() {
		var entry domain.LogEntry
		if err := rows.Scan(
			&entry.ID,
			&entry.Timestamp,
			&entry.IngestedAt,
			&entry.Level,
			&entry.Service,
			&entry.Message,
			&entry.Metadata,
		); err != nil {
			return domain.SearchResult{}, fmt.Errorf("scan log: %w", err)
		}

		logs = append(logs, entry)
	}

	if err := rows.Err(); err != nil {
		return domain.SearchResult{}, fmt.Errorf("iterate logs: %w", err)
	}

	hasMore := false
	var nextCursor string
	if len(logs) > filter.Limit {
		hasMore = true
		logs = logs[:filter.Limit]

		last := logs[len(logs)-1]
		nextCursor = domain.EncodeCursor(last.Timestamp, last.ID)
	}

	return domain.SearchResult{
		Logs:       logs,
		HasMore:    hasMore,
		NextCursor: nextCursor,
	}, nil
}

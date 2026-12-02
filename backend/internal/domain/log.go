package domain

import (
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/goccy/go-json"
)

type LogLevel string

const (
	LevelDebug LogLevel = "DEBUG"
	LevelInfo  LogLevel = "INFO"
	LevelWarn  LogLevel = "WARN"
	LevelError LogLevel = "ERROR"
	LevelFatal LogLevel = "FATAL"
)

func (l LogLevel) Normalize() LogLevel {
	switch l {
	case LevelDebug, LevelInfo, LevelWarn, LevelError, LevelFatal:
		return l
	default:
		return LogLevel(strings.ToUpper(strings.TrimSpace(string(l))))
	}
}

func (l LogLevel) IsValid() bool {
	switch l.Normalize() {
	case LevelDebug, LevelInfo, LevelWarn, LevelError, LevelFatal:
		return true
	default:
		return false
	}
}

type LogEntry struct {
	ID         uuid.UUID       `json:"id" db:"id"`
	Timestamp  time.Time       `json:"timestamp" db:"timestamp"`
	IngestedAt time.Time       `json:"ingested_at" db:"ingested_at"`
	Level      LogLevel        `json:"level" db:"level"`
	Service    string          `json:"service" db:"service"`
	Message    string          `json:"message" db:"message"`
	Metadata   json.RawMessage `json:"metadata" db:"metadata"`
}

var (
	ErrEmptyService        = errors.New("service is empty")
	ErrEmptyMessage        = errors.New("message is empty")
	ErrInvalidLevel        = errors.New("level is invalid")
	ErrInvalidCursorFormat = errors.New("invalid cursor format")
)

var emptyMetadata = json.RawMessage("{}")

func (l *LogEntry) ValidateAndNormalize() error {
	if l.Service == "" {
		return ErrEmptyService
	}

	if l.Message == "" {
		return ErrEmptyMessage
	}

	l.Level = l.Level.Normalize()
	switch l.Level {
	case LevelDebug, LevelInfo, LevelWarn, LevelError, LevelFatal:
	default:
		return ErrInvalidLevel
	}

	if l.Timestamp.IsZero() {
		l.Timestamp = time.Now().UTC()
	}

	if len(l.Metadata) == 0 {
		l.Metadata = emptyMetadata
	}

	return nil
}

type Cursor struct {
	Timestamp time.Time
	ID        uuid.UUID
}

func EncodeCursor(ts time.Time, id uuid.UUID) string {
	raw := ts.UTC().Format(time.RFC3339Nano) + "|" + id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func DecodeCursor(s string) (*Cursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}

	tsStr, idStr, ok := strings.Cut(string(b), "|")
	if !ok {
		return nil, ErrInvalidCursorFormat
	}

	ts, err := time.Parse(time.RFC3339Nano, tsStr)
	if err != nil {
		return nil, err
	}

	id, err := uuid.Parse(idStr)
	if err != nil {
		return nil, err
	}

	return &Cursor{Timestamp: ts, ID: id}, nil
}

type SearchFilter struct {
	Service string
	Level   LogLevel
	Query   string
	From    *time.Time
	To      *time.Time
	Cursor  *Cursor
	Limit   int
}

type SearchResult struct {
	Logs       []LogEntry `json:"logs"`
	NextCursor string     `json:"next_cursor,omitempty"`
	HasMore    bool       `json:"has_more"`
}

func (s *SearchFilter) ValidateAndNormalize() error {
	s.Level = s.Level.Normalize()
	if s.Level != "" {
		switch s.Level {
		case LevelDebug, LevelInfo, LevelWarn, LevelError, LevelFatal:
		default:
			return ErrInvalidLevel
		}
	}

	if s.Limit <= 0 {
		s.Limit = 50
	}

	if s.Limit > 200 {
		s.Limit = 200
	}

	s.Service = strings.TrimSpace(s.Service)
	s.Query = strings.TrimSpace(s.Query)

	return nil
}

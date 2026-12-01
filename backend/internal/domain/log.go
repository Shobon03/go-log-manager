package domain

import (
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
	return LogLevel(strings.ToUpper(strings.TrimSpace(string(l))))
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
	ErrEmptyService = errors.New("service is empty")
	ErrEmptyMessage = errors.New("message is empty")
	ErrInvalidLevel = errors.New("level is invalid")
)

func (l *LogEntry) ValidateAndNormalize() error {
	if l.Service == "" {
		return ErrEmptyService
	}

	if l.Message == "" {
		return ErrEmptyMessage
	}

	if !l.Level.IsValid() {
		return ErrInvalidLevel
	}

	if l.Timestamp.IsZero() {
		l.Timestamp = time.Now().UTC()
	}

	if len(l.Metadata) == 0 {
		l.Metadata = json.RawMessage("{}")
	}

	l.Level = l.Level.Normalize()

	return nil
}

type SearchFilter struct {
	Service string
	Level   LogLevel
	Query   string
	From    *time.Time
	To      *time.Time
	Cursor  uuid.UUID
	Limit   int
}

type SearchResult struct {
	Logs       []LogEntry `json:"logs"`
	NextCursor string     `json:"next_cursor,omitempty"`
	HasMore    bool       `json:"has_more"`
}

func (s *SearchFilter) ValidateAndNormalize() error {
	if s.Level != "" {
		if !s.Level.IsValid() {
			return ErrInvalidLevel
		}

		s.Level = s.Level.Normalize()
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

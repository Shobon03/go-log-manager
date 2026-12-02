package handler

import (
	"bytes"
	"context"
	"errors"
	"go-log-manager/internal/domain"
	"go-log-manager/internal/ingest"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/goccy/go-json"
)

type LogEnqueuer interface {
	EnqueueBatch(entries []domain.LogEntry) error
}

type LogSearcher interface {
	Search(ctx context.Context, filter domain.SearchFilter) (domain.SearchResult, error)
}

type Handler struct {
	enqueuer LogEnqueuer
	searcher LogSearcher
}

func NewHandler(enqueuer LogEnqueuer, searcher LogSearcher) *Handler {
	return &Handler{
		enqueuer: enqueuer,
		searcher: searcher,
	}
}

var (
	ErrInvalidJSONPayload = errors.New("invalid json payload")
	ErrInvalidJSONObject  = errors.New("invalid json object")
)

const maxBodyBytes = 1 << 20

var bufPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 32*1024))
	},
}

func decodeJSON[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	var t T

	buf := bufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if buf.Cap() <= 256*1024 {
			bufPool.Put(buf)
		}
	}()

	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if _, err := buf.ReadFrom(r.Body); err != nil {
		return t, ErrInvalidJSONPayload
	}

	dec := json.NewDecoder(bytes.NewReader(buf.Bytes()))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&t); err != nil {
		return t, ErrInvalidJSONPayload
	}

	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return t, ErrInvalidJSONObject
	}

	return t, nil
}

func (h *Handler) handleIngest(w http.ResponseWriter, r *http.Request) {
	entries, err := decodeJSON[[]domain.LogEntry](w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	for i := range entries {
		if err := entries[i].ValidateAndNormalize(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}

	if err := h.enqueuer.EnqueueBatch(entries); err != nil {
		if errors.Is(err, ingest.ErrQueueFull) {
			http.Error(w, err.Error(), http.StatusTooManyRequests)
			return
		}

		if errors.Is(err, ingest.ErrIngestorClosed) {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}

		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := domain.SearchFilter{
		Service: q.Get("service"),
		Level:   domain.LogLevel(q.Get("level")),
		Query:   q.Get("q"),
	}

	if q.Get("from") != "" {
		from, err := time.Parse(time.RFC3339, q.Get("from"))
		if err != nil {
			http.Error(w, "invalid 'from' time", http.StatusBadRequest)
			return
		}

		filter.From = &from
	}

	if q.Get("to") != "" {
		to, err := time.Parse(time.RFC3339, q.Get("to"))
		if err != nil {
			http.Error(w, "invalid 'to' time", http.StatusBadRequest)
			return
		}

		filter.To = &to
	}

	if raw := q.Get("cursor"); raw != "" {
		cursor, err := domain.DecodeCursor(raw)
		if err != nil {
			http.Error(w, "invalid 'cursor'", http.StatusBadRequest)
			return
		}

		filter.Cursor = cursor
	}

	if q.Get("limit") != "" {
		limit, err := strconv.Atoi(q.Get("limit"))
		if err != nil {
			http.Error(w, "invalid 'limit'", http.StatusBadRequest)
			return
		}

		filter.Limit = limit
	}

	if err := filter.ValidateAndNormalize(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	result, err := h.searcher.Search(ctx, filter)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			slog.Warn("search logs timed out", "service", filter.Service, "level", filter.Level)
			http.Error(w, "search timeout", http.StatusGatewayTimeout)
			return
		}

		if errors.Is(err, context.Canceled) {
			return
		}

		slog.Error("failed to search logs", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	buf := bufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if buf.Cap() <= 256*1024 {
			bufPool.Put(buf)
		}
	}()

	if err := json.NewEncoder(buf).Encode(result); err != nil {
		slog.Error("failed to encode search result", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	v1 := http.NewServeMux()
	v1.HandleFunc("POST /logs", h.handleIngest)
	v1.HandleFunc("GET /logs", h.handleSearch)

	mux.Handle("/api/v1/", http.StripPrefix("/api/v1", v1))

	return mux
}

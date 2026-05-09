package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"loggineserver/internal/store"
)

type eventStore interface {
	InsertEvents(ctx context.Context, events []store.Event) error
	QueryEvents(ctx context.Context, q store.Query) ([]store.Event, error)
}

type Server struct {
	store  eventStore
	apiKey string
}

type batchRequest struct {
	Events []store.Event `json:"events"`
}

func NewServer(store eventStore, apiKey string) *Server {
	return &Server{store: store, apiKey: apiKey}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("POST /logs", s.withAuth(s.handlePostLog))
	mux.HandleFunc("POST /logs/batch", s.withAuth(s.handlePostBatch))
	mux.HandleFunc("GET /logs", s.withAuth(s.handleGetLogs))
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handlePostLog(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	var event store.Event
	if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := s.store.InsertEvents(r.Context(), []store.Event{event}); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrInvalidEvent) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int{"inserted": 1})
}

func (s *Server) handlePostBatch(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	var req batchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := s.store.InsertEvents(r.Context(), req.Events); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrInvalidEvent) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int{"inserted": len(req.Events)})
}

func (s *Server) handleGetLogs(w http.ResponseWriter, r *http.Request) {
	q, err := parseQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	events, err := s.store.QueryEvents(r.Context(), q)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"events": events,
		"limit":  q.Limit,
		"offset": q.Offset,
		"count":  len(events),
	})
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.apiKey != "" && r.Header.Get("X-Log-API-Key") != s.apiKey {
			writeError(w, http.StatusUnauthorized, "missing or invalid API key")
			return
		}
		next(w, r)
	}
}

func parseQuery(r *http.Request) (store.Query, error) {
	values := r.URL.Query()
	q := store.Query{
		Level:    values.Get("level"),
		Source:   values.Get("source"),
		Category: values.Get("category"),
		Limit:    100,
	}

	if raw := values.Get("from"); raw != "" {
		ts, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return q, errors.New("from must be RFC3339/RFC3339Nano")
		}
		q.From = &ts
	}
	if raw := values.Get("to"); raw != "" {
		ts, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return q, errors.New("to must be RFC3339/RFC3339Nano")
		}
		q.To = &ts
	}
	if raw := values.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 {
			return q, errors.New("limit must be a positive integer")
		}
		q.Limit = limit
	}
	if raw := values.Get("offset"); raw != "" {
		offset, err := strconv.Atoi(raw)
		if err != nil || offset < 0 {
			return q, errors.New("offset must be a non-negative integer")
		}
		q.Offset = offset
	}
	return q, nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

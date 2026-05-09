package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"loggineserver/internal/store"
)

type fakeStore struct {
	inserted []store.Event
	events   []store.Event
	query    store.Query
}

func (f *fakeStore) InsertEvents(ctx context.Context, events []store.Event) error {
	f.inserted = events
	return nil
}

func (f *fakeStore) QueryEvents(ctx context.Context, q store.Query) ([]store.Event, error) {
	f.query = q
	return f.events, nil
}

func TestPostLogRequiresAPIKey(t *testing.T) {
	s := NewServer(&fakeStore{}, "secret")
	req := httptest.NewRequest(http.MethodPost, "/logs", bytes.NewBufferString(`{}`))
	rec := httptest.NewRecorder()

	s.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestPostBatch(t *testing.T) {
	store := &fakeStore{}
	s := NewServer(store, "")
	body := bytes.NewBufferString(`{"events":[{"ts":"2026-05-08T14:22:31.123-07:00","level":"info","message":"ok","context":{}}]}`)
	req := httptest.NewRequest(http.MethodPost, "/logs/batch", body)
	rec := httptest.NewRecorder()

	s.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d, want %d: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if len(store.inserted) != 1 {
		t.Fatalf("inserted %d events, want 1", len(store.inserted))
	}
}

func TestGetLogsParsesFilters(t *testing.T) {
	store := &fakeStore{events: []store.Event{{ID: 1, TS: "2026-05-08T14:22:31.123-07:00", Level: "error", Message: "ok"}}}
	s := NewServer(store, "")
	req := httptest.NewRequest(http.MethodGet, "/logs?level=error&source=4d-server&limit=50&offset=10", nil)
	rec := httptest.NewRecorder()

	s.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want %d", rec.Code, http.StatusOK)
	}
	if store.query.Level != "error" || store.query.Source != "4d-server" || store.query.Limit != 50 || store.query.Offset != 10 {
		t.Fatalf("unexpected query: %+v", store.query)
	}

	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("response JSON: %v", err)
	}
	if payload["count"].(float64) != 1 {
		t.Fatalf("count = %v, want 1", payload["count"])
	}
}

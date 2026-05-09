package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestInsertAndQueryEvents(t *testing.T) {
	db := t.TempDir() + "/logs.sqlite"
	s, err := OpenSQLite(db, 30)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer s.Close()

	event := Event{
		TS:       "2026-05-08T14:22:31.123-07:00",
		Level:    "ERROR",
		Source:   "4d-server",
		Category: "invoice.posting",
		Message:  "Failed to post invoice",
		Context:  json.RawMessage(`{"invoice_id":12345}`),
	}
	if err := s.InsertEvents(context.Background(), []Event{event}); err != nil {
		t.Fatalf("InsertEvents: %v", err)
	}

	events, err := s.QueryEvents(context.Background(), Query{Level: "error", Source: "4d-server", Limit: 10})
	if err != nil {
		t.Fatalf("QueryEvents: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	if events[0].Level != "error" || events[0].Message != event.Message {
		t.Fatalf("unexpected event: %+v", events[0])
	}
}

func TestCleanupRetention(t *testing.T) {
	db := t.TempDir() + "/logs.sqlite"
	s, err := OpenSQLite(db, 30)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer s.Close()

	old := time.Now().AddDate(0, 0, -31).Format(time.RFC3339Nano)
	recent := time.Now().Format(time.RFC3339Nano)
	events := []Event{
		{TS: old, Level: "info", Message: "old"},
		{TS: recent, Level: "info", Message: "recent"},
	}
	if err := s.InsertEvents(context.Background(), events); err != nil {
		t.Fatalf("InsertEvents: %v", err)
	}

	deleted, err := s.CleanupRetention(context.Background(), 30)
	if err != nil {
		t.Fatalf("CleanupRetention: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted %d rows, want 1", deleted)
	}
}

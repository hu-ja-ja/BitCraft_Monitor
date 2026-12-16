package bitcraft

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestPortsFallbackIsNotCached(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if calls.Load() == 1 {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, `{"sources":{"idc-7":{"port":3999}}}`)
	}))
	defer srv.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := NewAPI(log)
	a.Base = srv.URL
	ports, ok := a.Ports(context.Background())
	if ok {
		t.Fatal("first Ports ok = true, want fallback")
	}
	if got := ports[7]; got != 3007 {
		t.Fatalf("fallback port = %d, want 3007", got)
	}
	ports, ok = a.Ports(context.Background())
	if !ok {
		t.Fatal("second Ports ok = false, want fetched ports")
	}
	if got := ports[7]; got != 3999 {
		t.Fatalf("fetched port = %d, want 3999", got)
	}
	if _, ok := a.Ports(context.Background()); !ok {
		t.Fatal("cached Ports ok = false")
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("health calls = %d, want 2", got)
	}
}

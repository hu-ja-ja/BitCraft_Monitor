package bitcraft

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestRequestClockSync(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprintf(w, `{"__timestamp_micros_since_unix_epoch__":%d}`, time.Now().UnixMicro())
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHub(&API{Base: "http://" + u.Hostname(), HTTP: srv.Client(), Log: log}, log, t.TempDir())
	h.ctx = context.Background()

	h.requestClockSync(port, "idc-12")
	deadline := time.Now().Add(2 * time.Second)
	for !h.clockSynced.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !h.clockSynced.Load() {
		t.Fatalf("clock not synced, hits=%d", hits.Load())
	}
	if got := h.serverNow(); got.Sub(time.Now()).Abs() > time.Second {
		t.Fatalf("serverNow = %v, want near now", got)
	}
	if got := hits.Load(); got != clockSamples {
		t.Fatalf("hits = %d, want %d", got, clockSamples)
	}
	h.requestClockSync(port, "idc-12")
	time.Sleep(50 * time.Millisecond)
	if got := hits.Load(); got != clockSamples {
		t.Fatalf("throttled hits = %d, want %d", got, clockSamples)
	}
}

func TestSampleClockPicksLowestRTT(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		delay := 80 * time.Millisecond
		ahead := 60 * time.Second
		if hits.Add(1) == 2 {
			delay = 0
			ahead = time.Second
		}
		time.Sleep(delay)
		fmt.Fprintf(w, `{"__timestamp_micros_since_unix_epoch__":%d}`, time.Now().Add(ahead).UnixMicro())
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	offset, ok := sampleClock(ctx, srv.Client(), srv.URL)
	if !ok {
		t.Fatal("sampleClock failed")
	}
	if offset < 500*time.Millisecond || offset > 10*time.Second {
		t.Fatalf("offset = %v, want the fast sample near 1s (slow sample is 60s)", offset)
	}
}

func TestFetchTimestampRejectsBadBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{}`)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := fetchTimestamp(ctx, srv.Client(), srv.URL); err == nil {
		t.Fatal("empty timestamp accepted")
	}
}

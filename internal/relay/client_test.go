package relay

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestSubscriptionErrorEndsConnection(t *testing.T) {
	c := &Client{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	_, err := c.handle([]byte(`{"SubscriptionError":{"error":"no such table"}}`))
	if !errors.Is(err, errSubscriptionRejected) {
		t.Fatalf("err = %v", err)
	}
}

func TestFetchSnapshotMalformedSubscriptionError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		if _, _, err := conn.Read(r.Context()); err != nil {
			return
		}
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"SubscriptionError":{"error":123}}`))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	_, err := FetchSnapshot(ctx, url, []string{"SELECT * FROM player_state"})
	if err == nil {
		t.Fatal("err = nil, want subscription rejected")
	}
	if !strings.Contains(err.Error(), `{"error":123}`) {
		t.Fatalf("err = %q, want the raw payload as fallback text", err)
	}
}

func TestTransactionUpdateTime(t *testing.T) {
	c := &Client{}
	var got Batch
	c.OnUpdate = func(b Batch) { got = b }
	_, err := c.handle([]byte(`{"TransactionUpdate":{
		"status":{"Committed":{"tables":[]}},
		"timestamp":{"__timestamp_micros_since_unix_epoch__":1797348078805195}
	}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.At.UnixMicro() != 1797348078805195 {
		t.Fatalf("transaction time = %v", got.At)
	}
}

func TestPingLoopMeasuresRoundTrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			if _, _, err := conn.Read(r.Context()); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	c := NewClient(1, url, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	go func() {
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()
	go c.pingLoop(ctx, conn)
	deadline := time.Now().Add(2 * time.Second)
	for c.PingMillis() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := c.PingMillis(); got < 1 {
		t.Fatalf("ping = %d ms, want >= 1", got)
	}
}

func TestStaleReloadIsSkippedAfterConnect(t *testing.T) {
	subscribes := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			_, data, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			subscribes <- string(data)
			_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"InitialSubscription":{"database_update":{"tables":[]}}}`))
		}
	}))
	defer srv.Close()

	var query atomic.Value
	query.Store("SELECT 1")
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	c := NewClient(1, url, nil, func() []string {
		return []string{query.Load().(string)}
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.Reload()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go c.Run(ctx)

	select {
	case <-subscribes:
	case <-time.After(2 * time.Second):
		t.Fatal("no initial subscribe")
	}
	select {
	case second := <-subscribes:
		t.Fatalf("unexpected duplicate subscribe: %s", second)
	case <-time.After(150 * time.Millisecond):
	}

	query.Store("SELECT 2")
	c.Reload()
	select {
	case second := <-subscribes:
		if !strings.Contains(second, "SELECT 2") {
			t.Fatalf("resubscribe = %s, want updated query", second)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no resubscribe after Reload")
	}
}

func TestInitialSubscriptionTimeout(t *testing.T) {
	old := subscribeTimeout
	subscribeTimeout = 100 * time.Millisecond
	defer func() { subscribeTimeout = old }()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		if _, _, err := conn.Read(r.Context()); err != nil {
			return
		}
		for {
			if _, _, err := conn.Read(r.Context()); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	c := NewClient(1, url, nil, func() []string {
		return []string{"SELECT 1"}
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := time.Now()
	liveFor, err := c.once(ctx)
	if !errors.Is(err, errSubscribeTimeout) {
		t.Fatalf("err = %v, want %v", err, errSubscribeTimeout)
	}
	if liveFor != 0 {
		t.Fatalf("liveFor = %v, want 0", liveFor)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("timed out after %v", elapsed)
	}
}

func TestReconnectBackoff(t *testing.T) {
	d := reconnectMin
	for _, want := range []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 60 * time.Second, 60 * time.Second} {
		if d != want {
			t.Fatalf("backoff = %v, want %v", d, want)
		}
		d = nextBackoff(d)
	}
	if got := reconnectBase(40*time.Second, 10*time.Second); got != 40*time.Second {
		t.Fatalf("flapping reset = %v, want 40s", got)
	}
	if got := reconnectBase(40*time.Second, stableLive); got != reconnectMin {
		t.Fatalf("stable reset = %v, want %v", got, reconnectMin)
	}
	for i := 0; i < 100; i++ {
		got := jitter(reconnectMax)
		if got < reconnectMax*4/5 || got > reconnectMax*6/5 {
			t.Fatalf("jitter = %v, want within 20 percent of %v", got, reconnectMax)
		}
	}
}

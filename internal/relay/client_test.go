package relay

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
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

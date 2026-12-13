package relay

import (
	"errors"
	"io"
	"log/slog"
	"testing"
)

func TestSubscriptionErrorEndsConnection(t *testing.T) {
	c := &Client{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	_, err := c.handle([]byte(`{"SubscriptionError":{"error":"no such table"}}`))
	if !errors.Is(err, errSubscriptionRejected) {
		t.Fatalf("err = %v", err)
	}
}

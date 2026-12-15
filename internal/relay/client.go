package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// State is a connection state shown in the UI.
type State int

const (
	StateConnecting State = iota
	StateLive
	StateReconnecting
)

// Status reports a connection state change.
type Status struct {
	State State
	Err   error
}

// errSubscriptionRejected ends the connection so Run reconnects with backoff
// instead of sitting on a socket with no subscription.
var errSubscriptionRejected = errors.New("subscription rejected")

// Stats counts what a client asked of the relay, for the app's usage log.
// Values are cumulative for the client's life.
type Stats struct {
	dials      atomic.Int64
	subscribes atomic.Int64
	bytes      atomic.Int64
}

// Counts returns the cumulative dials, subscription requests and bytes read.
func (s *Stats) Counts() (dials, subscribes, bytes int64) {
	return s.dials.Load(), s.subscribes.Load(), s.bytes.Load()
}

// Client keeps one read-only subscription alive and reconnects on failure.
type Client struct {
	Region  int
	URL     string
	Queries func() []string
	Schema  *Schema
	Log     *slog.Logger

	OnSnapshot func(Batch)
	OnUpdate   func(Batch)
	OnStatus   func(Status)

	Stats Stats

	reload    chan struct{}
	reqID     atomic.Uint64
	write     sync.Mutex
	pingMs    atomic.Int64
	pingEvery atomic.Int64
	pingWake  chan struct{}
}

const defaultPingInterval = 30 * time.Second

// NewClient builds a client. Queries is called whenever a subscription is
// (re)sent, so the query set may change over the client's life.
func NewClient(region int, url string, schema *Schema, queries func() []string, log *slog.Logger) *Client {
	return &Client{
		Region:   region,
		URL:      url,
		Queries:  queries,
		Schema:   schema,
		Log:      log,
		reload:   make(chan struct{}, 1),
		pingWake: make(chan struct{}, 1),
	}
}

// Reload asks the client to resend its subscription on the live connection.
func (c *Client) Reload() {
	select {
	case c.reload <- struct{}{}:
	default:
	}
}

// SetPingInterval sets how often the client pings the relay, and pings once
// now so the new interval takes effect without waiting out the old one.
func (c *Client) SetPingInterval(d time.Duration) {
	if d <= 0 {
		d = defaultPingInterval
	}
	if c.pingEvery.Swap(int64(d)) == int64(d) {
		return
	}
	select {
	case c.pingWake <- struct{}{}:
	default:
	}
}

// PingMillis returns the last ping round trip in milliseconds, or 0 before
// the first measurement.
func (c *Client) PingMillis() int64 { return c.pingMs.Load() }

func (c *Client) status(s Status) {
	if c.OnStatus != nil {
		c.OnStatus(s)
	}
}

// Run reconnects until ctx is done.
func (c *Client) Run(ctx context.Context) {
	delay := 5 * time.Second
	for {
		live, err := c.once(ctx)
		if ctx.Err() != nil {
			return
		}
		if live {
			delay = 5 * time.Second
		}
		c.status(Status{State: StateReconnecting, Err: err})
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if delay < 60*time.Second {
			delay *= 2
			if delay > 60*time.Second {
				delay = 60 * time.Second
			}
		}
	}
}

// once runs one connection. It reports whether a subscription snapshot was
// received before the connection ended.
func (c *Client) once(ctx context.Context) (bool, error) {
	c.Stats.dials.Add(1)
	c.pingMs.Store(0)
	c.status(Status{State: StateConnecting})
	dialCtx, cancelDial := context.WithTimeout(ctx, 20*time.Second)
	defer cancelDial()
	conn, _, err := websocket.Dial(dialCtx, c.URL, &websocket.DialOptions{
		Subprotocols: []string{"v1.json.spacetimedb"},
		HTTPHeader: http.Header{
			"User-Agent": []string{UserAgent},
		},
	})
	if err != nil {
		return false, err
	}
	conn.SetReadLimit(64 << 20)
	connCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer conn.Close(websocket.StatusNormalClosure, "bye")

	if err := c.sendSubscribe(connCtx, conn); err != nil {
		return false, err
	}

	go c.pingLoop(connCtx, conn)
	go c.reloadLoop(connCtx, conn)

	live := false
	for {
		typ, data, err := conn.Read(connCtx)
		if err != nil {
			return live, err
		}
		c.Stats.bytes.Add(int64(len(data)))
		if typ != websocket.MessageText {
			c.Log.Warn("unexpected binary relay frame", "region", c.Region, "bytes", len(data))
			continue
		}
		snapshot, err := c.handle(data)
		if err != nil {
			if errors.Is(err, errSubscriptionRejected) {
				return live, err
			}
			c.Log.Warn("relay message", "region", c.Region, "err", err)
			continue
		}
		if snapshot {
			live = true
			c.status(Status{State: StateLive})
		}
	}
}

func (c *Client) sendSubscribe(ctx context.Context, conn *websocket.Conn) error {
	queries := c.Queries()
	if len(queries) == 0 {
		return errors.New("no subscription queries")
	}
	id := c.reqID.Add(1)
	msg := struct {
		Subscribe struct {
			QueryStrings []string `json:"query_strings"`
			RequestID    uint64   `json:"request_id"`
		} `json:"Subscribe"`
	}{}
	msg.Subscribe.QueryStrings = queries
	msg.Subscribe.RequestID = id
	payload, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	c.write.Lock()
	defer c.write.Unlock()
	if err := conn.Write(ctx, websocket.MessageText, payload); err != nil {
		return err
	}
	c.Stats.subscribes.Add(1)
	return nil
}

func (c *Client) pingLoop(ctx context.Context, conn *websocket.Conn) {
	for {
		pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		start := time.Now()
		err := conn.Ping(pingCtx)
		cancel()
		if err != nil {
			c.pingMs.Store(0)
			_ = conn.Close(websocket.StatusGoingAway, "ping failed")
			return
		}
		ms := time.Since(start).Milliseconds()
		if ms < 1 {
			ms = 1
		}
		c.pingMs.Store(ms)
		every := time.Duration(c.pingEvery.Load())
		if every <= 0 {
			every = defaultPingInterval
		}
		timer := time.NewTimer(every)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-c.pingWake:
			timer.Stop()
		}
	}
}

func (c *Client) reloadLoop(ctx context.Context, conn *websocket.Conn) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.reload:
			if err := c.sendSubscribe(ctx, conn); err != nil {
				_ = conn.Close(websocket.StatusInternalError, "resubscribe failed")
				return
			}
		}
	}
}

// handle decodes one server message. It reports true for an initial
// subscription snapshot.
func (c *Client) handle(data []byte) (bool, error) {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(data, &envelope); err != nil {
		return false, fmt.Errorf("decode message: %w", err)
	}
	if _, ok := envelope["IdentityToken"]; ok {
		return false, nil
	}
	if raw, ok := envelope["InitialSubscription"]; ok {
		var msg struct {
			DatabaseUpdate json.RawMessage `json:"database_update"`
		}
		if err := json.Unmarshal(raw, &msg); err != nil {
			return false, err
		}
		batch, err := decodeTableUpdates(msg.DatabaseUpdate, c.Schema)
		if err != nil {
			return false, err
		}
		if c.OnSnapshot != nil {
			c.OnSnapshot(Batch{Tables: batch})
		}
		return true, nil
	}
	if raw, ok := envelope["SubscriptionError"]; ok {
		var msg struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(raw, &msg); err != nil {
			return false, err
		}
		if msg.Error == "" {
			msg.Error = string(raw)
		}
		return false, fmt.Errorf("%w: %.240s", errSubscriptionRejected, msg.Error)
	}
	if raw, ok := envelope["TransactionUpdate"]; ok {
		var msg struct {
			Status    map[string]json.RawMessage `json:"status"`
			Timestamp json.RawMessage            `json:"timestamp"`
		}
		if err := json.Unmarshal(raw, &msg); err != nil {
			return false, err
		}
		committed, ok := msg.Status["Committed"]
		if !ok {
			committed, ok = msg.Status["committed"]
		}
		if !ok {
			if failed, ok := msg.Status["Failed"]; ok {
				return false, fmt.Errorf("transaction failed: %.240s", failed)
			}
			return false, fmt.Errorf("transaction status: %v", keys(msg.Status))
		}
		batch, err := decodeTableUpdates(committed, c.Schema)
		if err != nil {
			return false, err
		}
		if c.OnUpdate != nil {
			c.OnUpdate(Batch{Tables: batch, At: transactionTime(msg.Timestamp)})
		}
		return false, nil
	}
	c.Log.Debug("relay message", "region", c.Region, "keys", keys(envelope))
	return false, nil
}

func transactionTime(raw json.RawMessage) time.Time {
	if len(raw) == 0 {
		return time.Time{}
	}
	var ts struct {
		Micros int64 `json:"__timestamp_micros_since_unix_epoch__"`
	}
	if err := json.Unmarshal(raw, &ts); err != nil || ts.Micros <= 0 {
		return time.Time{}
	}
	return time.UnixMicro(ts.Micros)
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// FetchSnapshot opens a short-lived connection, reads one InitialSubscription
// and closes it. It is used for the static game data download.
func FetchSnapshot(ctx context.Context, url string, queries []string) (Batch, error) {
	conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		Subprotocols: []string{"v1.json.spacetimedb"},
		HTTPHeader: http.Header{
			"User-Agent": []string{UserAgent},
		},
	})
	if err != nil {
		return Batch{}, err
	}
	defer conn.Close(websocket.StatusNormalClosure, "bye")
	conn.SetReadLimit(128 << 20)

	msg := struct {
		Subscribe struct {
			QueryStrings []string `json:"query_strings"`
			RequestID    uint64   `json:"request_id"`
		} `json:"Subscribe"`
	}{}
	msg.Subscribe.QueryStrings = queries
	msg.Subscribe.RequestID = 1
	payload, err := json.Marshal(msg)
	if err != nil {
		return Batch{}, err
	}
	if err := conn.Write(ctx, websocket.MessageText, payload); err != nil {
		return Batch{}, err
	}

	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			return Batch{}, err
		}
		if typ != websocket.MessageText {
			continue
		}
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(data, &envelope); err != nil {
			return Batch{}, err
		}
		if _, ok := envelope["IdentityToken"]; ok {
			continue
		}
		raw, ok := envelope["InitialSubscription"]
		if !ok {
			if raw, failed := envelope["SubscriptionError"]; failed {
				var msg struct {
					Error string `json:"error"`
				}
				_ = json.Unmarshal(raw, &msg)
				if msg.Error == "" {
					msg.Error = string(raw)
				}
				return Batch{}, fmt.Errorf("subscription rejected: %.240s", msg.Error)
			}
			if _, failed := envelope["Failure"]; failed {
				return Batch{}, fmt.Errorf("subscription rejected")
			}
			continue
		}
		var sub struct {
			DatabaseUpdate json.RawMessage `json:"database_update"`
		}
		if err := json.Unmarshal(raw, &sub); err != nil {
			return Batch{}, err
		}
		return decodeBatchTables(sub.DatabaseUpdate)
	}
}

func decodeBatchTables(raw json.RawMessage) (Batch, error) {
	tables, err := decodeTableUpdates(raw, fallbackSchema())
	if err != nil {
		return Batch{}, err
	}
	return Batch{Tables: tables}, nil
}

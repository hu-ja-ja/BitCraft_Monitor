package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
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

// errSubscribeTimeout ends a connection whose InitialSubscription never came.
var errSubscribeTimeout = errors.New("subscription timed out")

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
	reloadSeq atomic.Uint64
	reqID     atomic.Uint64
	write     sync.Mutex
	pingMs    atomic.Int64
	pingEvery atomic.Int64
	pingWake  chan struct{}
}

const (
	defaultPingInterval = 30 * time.Second
	reconnectMin        = 5 * time.Second
	reconnectMax        = 60 * time.Second
	// stableLive is how long a subscription must stay live before its drop
	// resets the reconnect backoff, so a flapping relay is not hammered.
	stableLive = 30 * time.Second
)

// subscribeTimeout bounds the wait for an InitialSubscription. It is
// generous so an overloaded relay can still deliver a large snapshot.
var subscribeTimeout = 60 * time.Second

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
	c.reloadSeq.Add(1)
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
	base := reconnectMin
	for {
		liveFor, err := c.once(ctx)
		if ctx.Err() != nil {
			return
		}
		base = reconnectBase(base, liveFor)
		c.status(Status{State: StateReconnecting, Err: err})
		select {
		case <-ctx.Done():
			return
		case <-time.After(jitter(base)):
		}
		base = nextBackoff(base)
	}
}

// reconnectBase resets the backoff only after a connection stayed live long
// enough to count as healthy, not merely after it delivered one snapshot.
func reconnectBase(base, liveFor time.Duration) time.Duration {
	if liveFor >= stableLive {
		return reconnectMin
	}
	return base
}

func nextBackoff(d time.Duration) time.Duration {
	if d < reconnectMin {
		return reconnectMin
	}
	d *= 2
	if d > reconnectMax {
		return reconnectMax
	}
	return d
}

// jitter spreads reconnects by up to 20 percent either way, so clients and
// regions do not all return to the relay at the same moment after an outage.
func jitter(d time.Duration) time.Duration {
	window := d * 2 / 5
	return d - d/5 + time.Duration(rand.Int64N(int64(window)+1))
}

// once runs one connection. It reports how long the subscription was live
// after its first snapshot.
func (c *Client) once(ctx context.Context) (liveFor time.Duration, err error) {
	c.Stats.dials.Add(1)
	c.pingMs.Store(0)
	c.status(Status{State: StateConnecting})
	dialCtx, cancelDial := context.WithTimeout(ctx, 20*time.Second)
	defer cancelDial()
	opts := dialOptions()
	conn, _, err := websocket.Dial(dialCtx, c.URL, &opts)
	if err != nil {
		return 0, err
	}
	conn.SetReadLimit(64 << 20)
	connCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() {
		if errors.Is(err, errSubscriptionRejected) || ctx.Err() != nil {
			_ = conn.Close(websocket.StatusNormalClosure, "bye")
			return
		}
		_ = conn.CloseNow()
	}()

	seq, err := c.sendSubscribe(connCtx, conn)
	if err != nil {
		return 0, err
	}

	var timedOut atomic.Bool
	timer := time.AfterFunc(subscribeTimeout, func() {
		timedOut.Store(true)
		cancel()
	})
	defer timer.Stop()

	go c.pingLoop(connCtx, conn)
	go c.reloadLoop(connCtx, conn, seq)

	var liveSince time.Time
	for {
		typ, data, err := conn.Read(connCtx)
		if err != nil {
			if liveSince.IsZero() && timedOut.Load() {
				return 0, errSubscribeTimeout
			}
			return liveDuration(liveSince), err
		}
		c.Stats.bytes.Add(int64(len(data)))
		if typ != websocket.MessageText {
			c.Log.Warn("unexpected binary relay frame", "region", c.Region, "bytes", len(data))
			continue
		}
		snapshot, err := c.handle(data)
		if err != nil {
			if errors.Is(err, errSubscriptionRejected) {
				return liveDuration(liveSince), err
			}
			c.Log.Warn("relay message", "region", c.Region, "err", err)
			continue
		}
		if snapshot {
			if liveSince.IsZero() {
				liveSince = time.Now()
				timer.Stop()
			}
			c.status(Status{State: StateLive})
		}
	}
}

func liveDuration(since time.Time) time.Duration {
	if since.IsZero() {
		return 0
	}
	return time.Since(since)
}

func (c *Client) sendSubscribe(ctx context.Context, conn *websocket.Conn) (uint64, error) {
	// Capture the reload generation before reading the queries, so a Reload
	// that lands during the read is sent again by reloadLoop.
	seq := c.reloadSeq.Load()
	queries := c.Queries()
	if len(queries) == 0 {
		return seq, errors.New("no subscription queries")
	}
	id := c.reqID.Add(1)
	payload, err := subscribePayload(queries, id)
	if err != nil {
		return seq, err
	}
	c.write.Lock()
	defer c.write.Unlock()
	if err := conn.Write(ctx, websocket.MessageText, payload); err != nil {
		return seq, err
	}
	c.Stats.subscribes.Add(1)
	return seq, nil
}

func (c *Client) pingLoop(ctx context.Context, conn *websocket.Conn) {
	// A wake queued while disconnected is stale: this loop pings first anyway.
	select {
	case <-c.pingWake:
	default:
	}
	for {
		pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		start := time.Now()
		err := conn.Ping(pingCtx)
		cancel()
		if err != nil {
			c.pingMs.Store(0)
			_ = conn.CloseNow()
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

func (c *Client) reloadLoop(ctx context.Context, conn *websocket.Conn, sentSeq uint64) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.reload:
			// A token queued before this connection is stale: the initial
			// subscribe already carried any change up to sentSeq.
			if c.reloadSeq.Load() == sentSeq {
				continue
			}
			seq, err := c.sendSubscribe(ctx, conn)
			if err != nil {
				_ = conn.CloseNow()
				return
			}
			sentSeq = seq
		}
	}
}

// handle decodes one server message. It reports true for an initial
// subscription snapshot.
func (c *Client) handle(data []byte) (bool, error) {
	envelope, err := decodeEnvelope(data)
	if err != nil {
		return false, fmt.Errorf("decode message: %w", err)
	}
	if _, ok := envelope["IdentityToken"]; ok {
		return false, nil
	}
	if raw, ok := envelope["InitialSubscription"]; ok {
		batch, err := initialSubscriptionBatch(raw, c.Schema)
		if err != nil {
			return false, err
		}
		if c.OnSnapshot != nil {
			c.OnSnapshot(Batch{Tables: batch})
		}
		return true, nil
	}
	if raw, ok := envelope["SubscriptionError"]; ok {
		text, err := subscriptionErrorText(raw)
		if err != nil {
			return false, err
		}
		return false, fmt.Errorf("%w: %.240s", errSubscriptionRejected, text)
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
			return false, fmt.Errorf("transaction status: %v", slices.Sorted(maps.Keys(msg.Status)))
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
	c.Log.Debug("relay message", "region", c.Region, "keys", slices.Sorted(maps.Keys(envelope)))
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

// FetchSnapshot opens a short-lived connection, reads one InitialSubscription
// and closes it. It is used for the static game data download.
func FetchSnapshot(ctx context.Context, url string, queries []string) (Batch, error) {
	opts := dialOptions()
	conn, _, err := websocket.Dial(ctx, url, &opts)
	if err != nil {
		return Batch{}, err
	}
	defer conn.Close(websocket.StatusNormalClosure, "bye")
	conn.SetReadLimit(128 << 20)

	payload, err := subscribePayload(queries, 1)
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
		envelope, err := decodeEnvelope(data)
		if err != nil {
			return Batch{}, err
		}
		if _, ok := envelope["IdentityToken"]; ok {
			continue
		}
		raw, ok := envelope["InitialSubscription"]
		if !ok {
			if raw, failed := envelope["SubscriptionError"]; failed {
				text, subErr := subscriptionErrorText(raw)
				if subErr != nil {
					text = string(raw)
				}
				return Batch{}, fmt.Errorf("subscription rejected: %.240s", text)
			}
			if _, failed := envelope["Failure"]; failed {
				return Batch{}, fmt.Errorf("subscription rejected")
			}
			continue
		}
		tables, err := initialSubscriptionBatch(raw, fallbackSchema())
		if err != nil {
			return Batch{}, err
		}
		return Batch{Tables: tables}, nil
	}
}

// dialOptions are the dial settings every relay connection shares.
func dialOptions() websocket.DialOptions {
	return websocket.DialOptions{
		Subprotocols: []string{"v1.json.spacetimedb"},
		HTTPHeader: http.Header{
			"User-Agent": []string{UserAgent},
		},
	}
}

// subscribePayload builds the Subscribe message for a set of queries.
func subscribePayload(queries []string, id uint64) ([]byte, error) {
	msg := struct {
		Subscribe struct {
			QueryStrings []string `json:"query_strings"`
			RequestID    uint64   `json:"request_id"`
		} `json:"Subscribe"`
	}{}
	msg.Subscribe.QueryStrings = queries
	msg.Subscribe.RequestID = id
	return json.Marshal(msg)
}

// decodeEnvelope reads one server message's outer keys.
func decodeEnvelope(data []byte) (map[string]json.RawMessage, error) {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, err
	}
	return envelope, nil
}

// initialSubscriptionBatch decodes an InitialSubscription payload with the
// given schema.
func initialSubscriptionBatch(raw json.RawMessage, schema *Schema) ([]TableUpdate, error) {
	var msg struct {
		DatabaseUpdate json.RawMessage `json:"database_update"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil, err
	}
	return decodeTableUpdates(msg.DatabaseUpdate, schema)
}

// subscriptionErrorText reads a SubscriptionError payload, falling back to
// the raw payload when it carries no error field.
func subscriptionErrorText(raw json.RawMessage) (string, error) {
	var msg struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return "", err
	}
	if msg.Error == "" {
		return string(raw), nil
	}
	return msg.Error, nil
}

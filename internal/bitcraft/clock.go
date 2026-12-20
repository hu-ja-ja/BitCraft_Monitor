package bitcraft

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

const (
	clockSamples       = 5
	clockSampleTimeout = 5 * time.Second
	// clockResync is the shortest gap between endpoint samples. The server
	// clock is steady; reconnect and region changes are the natural resync
	// points, and this keeps a burst of live events from polling the relay.
	clockResync = 5 * time.Minute
	// clockStepTolerance is how far a transaction timestamp may differ from
	// the sampled clock before it is taken as the local clock having stepped.
	clockStepTolerance = 3 * time.Second
)

// noteServerTime records the server clock from a transaction timestamp. An
// endpoint sample is more accurate, so once one succeeded timestamps only
// serve as a fallback before the first sample and as a guard against the
// local clock stepping afterwards.
func (h *Hub) noteServerTime(at time.Time) {
	if at.IsZero() {
		return
	}
	if h.clockSynced.Load() && at.Sub(h.serverNow()).Abs() <= clockStepTolerance {
		return
	}
	h.setServerOffset(at.Sub(time.Now()))
}

// setServerOffset stores a server clock offset and restarts idle clocks when
// it changes, so a clock correction cannot add or hide idle time.
func (h *Hub) setServerOffset(offset time.Duration) {
	if h.serverOffset.Swap(int64(offset)) == int64(offset) {
		return
	}
	h.rebaseIdleClocks()
}

// rebaseIdleClocks restarts every region's idle activity times at the
// freshly corrected server time.
func (h *Hub) rebaseIdleClocks() {
	at := h.serverNow()
	h.mu.Lock()
	regions := make([]*Region, 0, len(h.regions))
	for _, r := range h.regions {
		regions = append(regions, r)
	}
	h.mu.Unlock()
	for _, r := range regions {
		if st := r.Store(); st != nil {
			st.RebaseIdle(at)
		}
	}
}

// serverNow is the current time on the game server, or the local clock until
// the clock is known.
func (h *Hub) serverNow() time.Time {
	return time.Now().Add(time.Duration(h.serverOffset.Load()))
}

// requestClockSync samples the relay's timestamp endpoint in the background,
// like the game client. One run is shared by all connections and repeated
// live events within clockResync do not resample.
func (h *Hub) requestClockSync(port int, db string) {
	if h == nil || h.api == nil {
		return
	}
	h.clockMu.Lock()
	if h.clockRunning || time.Since(h.clockAt) < clockResync {
		h.clockMu.Unlock()
		return
	}
	h.clockRunning = true
	h.clockMu.Unlock()

	baseCtx := h.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	url := fmt.Sprintf("%s:%d/v1/database/%s/unstable/timestamp", strings.TrimSuffix(h.api.Base, "/"), port, db)
	go func() {
		offset, ok := sampleClock(baseCtx, h.api.HTTP, url)
		h.clockMu.Lock()
		h.clockRunning = false
		h.clockAt = time.Now()
		h.clockMu.Unlock()
		if !ok {
			h.log.Debug("clock sync failed", "url", url)
			return
		}
		h.setServerOffset(offset)
		h.clockSynced.Store(true)
		h.log.Debug("clock sync", "offsetMs", offset.Milliseconds())
	}()
}

// sampleClock asks the endpoint a few times and keeps the sample with the
// lowest round trip. offset is server time minus local time at the round-trip
// midpoint.
func sampleClock(ctx context.Context, hc *http.Client, url string) (time.Duration, bool) {
	if hc == nil {
		hc = http.DefaultClient
	}
	var (
		best    time.Duration
		bestRTT time.Duration
		found   bool
	)
	for i := 0; i < clockSamples; i++ {
		sctx, cancel := context.WithTimeout(ctx, clockSampleTimeout)
		t0 := time.Now()
		ts, err := fetchTimestamp(sctx, hc, url)
		t1 := time.Now()
		cancel()
		if err != nil {
			continue
		}
		rtt := t1.Sub(t0)
		if !found || rtt < bestRTT {
			best = ts.Sub(t0.Add(rtt / 2))
			bestRTT = rtt
			found = true
		}
	}
	return best, found
}

func fetchTimestamp(ctx context.Context, hc *http.Client, url string) (time.Time, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return time.Time{}, err
	}
	req.Header.Set("User-Agent", relay.UserAgent)
	req.Header.Set("x-app-identifier", "BitCraft_Monitor")
	resp, err := hc.Do(req)
	if err != nil {
		return time.Time{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
	if err != nil {
		return time.Time{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return time.Time{}, fmt.Errorf("timestamp: %s", resp.Status)
	}
	var doc struct {
		Micros json.RawMessage `json:"__timestamp_micros_since_unix_epoch__"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return time.Time{}, err
	}
	micros, err := strconv.ParseInt(strings.Trim(string(doc.Micros), `"`), 10, 64)
	if err != nil || micros <= 0 {
		return time.Time{}, fmt.Errorf("timestamp: invalid value %q", string(doc.Micros))
	}
	return time.UnixMicro(micros), nil
}

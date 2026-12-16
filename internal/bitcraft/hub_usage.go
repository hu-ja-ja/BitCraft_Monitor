package bitcraft

import "time"

// usageLoop writes what the app asked of the relay once a minute, so a change
// that makes it chattier shows up in the log and not at the relay.
func (h *Hub) usageLoop() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
			h.logUsage()
		}
	}
}

// logUsage sums the counters of the regions connected now. A recreated
// region (new port) starts from zero, so the totals can drop at a restart;
// staticFetches below is a hub-lifetime count and does not.
func (h *Hub) logUsage() {
	h.mu.Lock()
	regions := make([]*Region, 0, len(h.regions))
	for _, reg := range h.regions {
		regions = append(regions, reg)
	}
	h.mu.Unlock()
	var dials, subscribes, bytesRead int64
	for _, reg := range regions {
		if s := reg.relayStats(); s != nil {
			d, sub, b := s.Counts()
			dials += d
			subscribes += sub
			bytesRead += b
		}
	}
	if h.global != nil {
		h.global.mu.Lock()
		client := h.global.client
		h.global.mu.Unlock()
		if client != nil {
			d, sub, b := client.Stats.Counts()
			dials += d
			subscribes += sub
			bytesRead += b
		}
	}
	h.log.Info("relay usage", "dials", dials, "subscribes", subscribes,
		"kib", bytesRead/1024, "staticFetches", h.staticFetches.Load())
}

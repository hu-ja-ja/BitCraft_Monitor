package bitcraft

import (
	"context"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Static returns the current game data, which may be nil while loading.
func (h *Hub) Static() *Static {
	h.staticMu.Lock()
	defer h.staticMu.Unlock()
	if h.staticView != nil {
		return h.staticView
	}
	return h.static
}

// staticBase returns the untranslated game data, the source the view is built
// from.
func (h *Hub) staticBase() *Static {
	h.staticMu.Lock()
	defer h.staticMu.Unlock()
	return h.static
}

// StaticStatus returns the loading state and last error.
func (h *Hub) StaticStatus() (StaticState, error) {
	h.staticMu.Lock()
	defer h.staticMu.Unlock()
	return h.staticState, h.staticErr
}

func (h *Hub) setStatic(s *Static, state StaticState, err error) {
	h.staticMu.Lock()
	if s != nil {
		h.static = s
	}
	h.staticState = state
	h.staticErr = err
	h.staticMu.Unlock()
	h.rebuildStatic()
}

func (h *Hub) loadStaticCache() {
	path := h.cacheDir + "/static.json"
	s, err := LoadStatic(path)
	if err != nil {
		h.log.Info("static cache not loaded", "err", err)
		return
	}
	h.setStatic(s, StaticReady, nil)
}

// staticAttemptGap keeps a failed fetch from retrying the whole game data,
// about 11 MB, on every launch.
const staticAttemptGap = 10 * time.Minute

// staticAttempt returns when the static data was last fetched, or the zero
// time when nothing trustworthy says: missing, corrupt, or dated in the
// future (the clock moved back after the note was written).
func staticAttempt(cacheDir string) time.Time {
	b, err := os.ReadFile(cacheDir + "/static-attempt")
	if err != nil {
		return time.Time{}
	}
	sec, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return time.Time{}
	}
	at := time.Unix(sec, 0)
	if at.After(time.Now()) {
		return time.Time{}
	}
	return at
}

func markStaticAttempt(cacheDir string, at time.Time) {
	_ = os.MkdirAll(cacheDir, 0o755)
	_ = os.WriteFile(cacheDir+"/static-attempt", []byte(strconv.FormatInt(at.Unix(), 10)), 0o644)
}

func clearStaticAttempt(cacheDir string) {
	_ = os.Remove(cacheDir + "/static-attempt")
}

// refreshStaticIfNeeded reports whether the data is usable for now. When a
// fetch is held off by the attempt gap it returns the remaining wait
// instead, so the loop sleeps until the gap expires without counting the
// hold-off as a failure; a failed attempt returns no wait, so the loop
// retries sooner than its 6-hour check.
func (h *Hub) refreshStaticIfNeeded() (usable bool, wait time.Duration) {
	s := h.staticBase()
	pending := staleStaticParts(s, time.Now())
	if len(pending) == 0 {
		return true, 0
	}
	if since := time.Since(staticAttempt(h.cacheDir)); since < staticAttemptGap {
		h.log.Info("static fetch held off", "since", since.Round(time.Second))
		return false, staticAttemptGap - since
	}
	h.staticFetches.Add(1)
	if s == nil {
		h.setStatic(nil, StaticLoading, nil)
	}
	urls := h.staticWSURLs()
	ctx, cancel := context.WithTimeout(h.ctx, 8*time.Minute)
	defer cancel()

	work := cloneStatic(s)
	left := make(map[string]bool, len(pending))
	for _, part := range pending {
		left[part.Name] = true
	}
	fetch := h.fetchPart
	if fetch == nil {
		fetch = fetchStaticPart
	}
	var lastErr error
	for _, url := range urls {
		for _, part := range pending {
			if !left[part.Name] {
				continue
			}
			data, err := fetch(ctx, url, part)
			if err != nil {
				lastErr = err
				h.log.Warn("static part fetch failed", "part", part.Name, "url", url, "err", err)
				continue
			}
			next := cloneStatic(work)
			part.Merge(next, data)
			next.FetchedAt = time.Now().UTC()
			next.Parts[part.Name] = next.FetchedAt
			if err := next.Save(h.cacheDir + "/static.json"); err != nil {
				h.log.Warn("static cache save failed", "err", err)
			}
			h.setStatic(next, StaticReady, nil)
			h.log.Info("static part fetched", "part", part.Name, "url", url)
			work = next
			delete(left, part.Name)
		}
		if len(left) == 0 {
			break
		}
	}
	if len(left) == 0 {
		clearStaticAttempt(h.cacheDir)
		return true, 0
	}
	// The note is only for failures that ran to completion. An exit during
	// the fetch leaves none (or the already expired old one), so the next
	// launch resumes the missing parts instead of waiting out the gap.
	if h.ctx.Err() == nil {
		markStaticAttempt(h.cacheDir, time.Now())
	}
	if s == nil && len(work.Parts) == 0 {
		h.setStatic(nil, StaticFailed, lastErr)
	}
	return false, 0
}

// staticWSURLs lists the fetch targets: the tracked accounts' regions first,
// then the first known relay region and region 14 as fallbacks.
func (h *Hub) staticWSURLs() []string {
	h.mu.Lock()
	regions := make([]int, 0, 3)
	for _, a := range h.accounts {
		if a.Region > 0 {
			regions = append(regions, a.Region)
		}
	}
	ports := make(map[int]int, len(h.ports))
	for k, v := range h.ports {
		ports[k] = v
	}
	h.mu.Unlock()

	if len(regions) == 0 {
		regions = append(regions, 14)
	}
	seen := map[int]bool{}
	var want []int
	add := func(region int) {
		if region <= 0 || seen[region] || len(want) >= 3 {
			return
		}
		seen[region] = true
		want = append(want, region)
	}
	for _, r := range regions {
		add(r)
	}
	var known []int
	for r := range ports {
		known = append(known, r)
	}
	sort.Ints(known)
	for _, r := range known {
		add(r)
	}
	add(14)

	urls := make([]string, 0, len(want))
	for _, r := range want {
		port := ports[r]
		if port == 0 {
			port = 3000 + r
		}
		urls = append(urls, websocketURL(r, port, false))
	}
	return urls
}

// retryDelay backs a failed metadata fetch off: 1m, 5m, 15m, 6h.
func retryDelay(d time.Duration) time.Duration {
	switch d {
	case time.Minute:
		return 5 * time.Minute
	case 5 * time.Minute:
		return 15 * time.Minute
	case 15 * time.Minute:
		return 6 * time.Hour
	default:
		return time.Minute
	}
}

func (h *Hub) staticLoop() {
	failDelay := time.Duration(0)
	wake := time.Duration(0)
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-time.After(wake):
			usable, wait := h.refreshStaticIfNeeded()
			switch {
			case usable:
				failDelay = 0
				wake = 6 * time.Hour
			case wait > 0:
				// Held off by the attempt gap: sleep out the rest of
				// the gap without advancing the failure backoff.
				wake = wait
			default:
				failDelay = retryDelay(failDelay)
				wake = failDelay
			}
		}
	}
}

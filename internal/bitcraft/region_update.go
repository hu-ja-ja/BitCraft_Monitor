package bitcraft

import (
	"slices"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func (r *Region) onSnapshot(b relay.Batch) {
	changed := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.store.Replace(b)
		r.synced = true
		r.live = true
		nextB := r.buildingIDsLocked()
		nextP := r.placeableIDsLocked()
		nextR := r.resourceIDsLocked()
		nextE := r.enemyIDsLocked()
		nextS := r.projectSiteIDsLocked()
		nextT := r.terraformIDsLocked()
		changed := !slices.Equal(nextB, r.buildings) || !slices.Equal(nextP, r.placeables) || !slices.Equal(nextR, r.resources) || !slices.Equal(nextE, r.enemies) ||
			!slices.Equal(nextS, r.sites) || !slices.Equal(nextT, r.terraforms)
		r.buildings = nextB
		r.placeables = nextP
		r.resources = nextR
		r.enemies = nextE
		r.sites = nextS
		r.terraforms = nextT
		return changed
	}()
	counts := map[string]int{}
	for _, t := range b.Tables {
		counts[t.Table] = len(t.Inserts)
	}
	r.hub.log.Debug("region snapshot", "region", r.region, "tables", len(b.Tables), "rows", counts)
	// A snapshot that changed the derived ids is followed by a resubscribe
	// for the rows behind them (notably placeable timers), so pruning must
	// wait for that snapshot: this one may claim there are no assets simply
	// because the timer rows were never asked for.
	if !changed && !r.reloadPending() {
		r.hub.pruneAssetRegions(r.region, r.store)
	}
	if changed {
		r.scheduleReload()
	}
}

func (r *Region) onUpdate(b relay.Batch) {
	r.hub.noteServerTime(b.At)
	changes := r.store.Apply(b)
	r.mu.Lock()
	synced := r.synced
	r.mu.Unlock()
	tracked := r.accountSet()

	for _, ch := range changes {
		switch ch.Table {
		case "player_state", "character_stats_state", "stamina_state", "progressive_action_state":
			r.hub.log.Debug("row change", "table", ch.Table, "key", ch.Key,
				"before", ch.Before != nil, "after", ch.After != nil)
		}
	}

	if synced && len(changes) > 0 {
		at := time.Now()
		if !b.At.IsZero() {
			at = b.At
		}
		if ev := DetectEvents(changes, r.store, r.hub.Static(), tracked, at); len(ev) > 0 {
			r.hub.notifyEvents(ev)
		}
	}
	prune := synced && hasAssetTable(b) && !r.reloadPending()
	if hasDynamicTable(b) && r.checkDynamic() {
		// The resubscribe this triggers brings the rows the asset check
		// needs; pruning against this batch could drop a live asset.
		prune = false
	}
	if prune {
		r.hub.pruneAssetRegions(r.region, r.store)
	}
}

func hasDynamicTable(b relay.Batch) bool {
	for _, t := range b.Tables {
		switch t.Table {
		case "passive_craft_state", "placeable_state", "player_action_state":
			return true
		}
	}
	return false
}

func hasAssetTable(b relay.Batch) bool {
	for _, t := range b.Tables {
		switch t.Table {
		case "passive_craft_state", "placeable_state", "placeable_growth_timer":
			return true
		}
	}
	return false
}

// checkDynamic resubscribes when the buildings or gathering targets the app
// needs to name or measure change. It reports whether such a resubscribe was
// triggered.
func (r *Region) checkDynamic() bool {
	changed := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		nextB := r.buildingIDsLocked()
		nextP := r.placeableIDsLocked()
		nextR := r.resourceIDsLocked()
		nextE := r.enemyIDsLocked()
		nextS := r.projectSiteIDsLocked()
		nextT := r.terraformIDsLocked()
		changed := !slices.Equal(nextB, r.buildings) || !slices.Equal(nextP, r.placeables) || !slices.Equal(nextR, r.resources) || !slices.Equal(nextE, r.enemies) ||
			!slices.Equal(nextS, r.sites) || !slices.Equal(nextT, r.terraforms)
		r.buildings = nextB
		r.placeables = nextP
		r.resources = nextR
		r.enemies = nextE
		r.sites = nextS
		r.terraforms = nextT
		return changed
	}()
	if changed {
		r.scheduleReload()
	}
	return changed
}

const (
	// reloadDebounce lets a burst of row changes settle before subscribing:
	// one transaction can touch the rows a reload is waiting for.
	reloadDebounce = time.Second
	// reloadGap is the shortest time between two subscriptions to one region.
	// The relay is a community service, and every resubscribe sends every row
	// again, so a player who crafts or gathers constantly must not turn into a
	// stream of subscriptions.
	reloadGap = 30 * time.Second
)

// reloadWait reports how long a resubscribe waits: the debounce, or the rest
// of the gap since the last one, whichever is longer. A zero last reload
// waits only the debounce.
func reloadWait(last, now time.Time) time.Duration {
	if last.IsZero() || last.After(now) {
		return reloadDebounce
	}
	if rest := last.Add(reloadGap).Sub(now); rest > reloadDebounce {
		return rest
	}
	return reloadDebounce
}

// reloadPending reports whether a resubscribe is scheduled but not sent yet.
func (r *Region) reloadPending() bool {
	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()
	return r.reloading
}

func (r *Region) scheduleReload() {
	r.reloadMu.Lock()
	if r.reloading {
		r.reloadMu.Unlock()
		return
	}
	r.reloading = true
	wait := reloadWait(r.lastReload, time.Now())
	r.reloadMu.Unlock()

	time.AfterFunc(wait, func() {
		if r.ctx.Err() != nil {
			r.reloadMu.Lock()
			r.reloading = false
			r.reloadMu.Unlock()
			return
		}
		r.mu.Lock()
		client := r.client
		r.synced = false
		r.mu.Unlock()
		r.reloadMu.Lock()
		r.reloading = false
		if client != nil {
			r.lastReload = time.Now()
		}
		r.reloadMu.Unlock()
		if client != nil {
			client.Reload()
		}
	})
}

func (r *Region) onStatus(s relay.Status) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.live = s.State == relay.StateLive
	if s.Err != nil {
		r.hub.log.Debug("relay status", "region", r.region, "state", s.State, "err", s.Err)
	}
}

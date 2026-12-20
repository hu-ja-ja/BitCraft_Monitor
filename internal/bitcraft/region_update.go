package bitcraft

import (
	"slices"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func (r *Region) onSnapshot(b relay.Batch) {
	if b.At.IsZero() && r.hub != nil {
		b.At = r.hub.serverNow()
	}
	changed := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.store.Replace(b)
		if r.liveIDs != nil {
			for _, id := range r.store.StickyAccounts() {
				if !r.liveIDs[id] {
					r.store.DropSticky(id)
				}
			}
		}
		if r.staminaStale {
			r.store.ResetStaminaCycles()
			r.staminaStale = false
		}
		r.synced = true
		r.live = true
		return r.refreshDerivedLocked()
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
	r.requestTargetFetch()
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

	if len(changes) > 0 {
		at := time.Now()
		if !b.At.IsZero() {
			at = b.At
		}
		// Spawns are read from transaction changes only, so they can run
		// while a resubscribe snapshot is pending without losing events.
		ev := DetectSpawns(changes, r.hub.Static(), tracked)
		if synced {
			ev = append(ev, DetectEvents(changes, r.store, r.hub.Static(), tracked, at)...)
		}
		if len(ev) > 0 {
			for _, e := range ev {
				switch e.Kind {
				case EventCraftDone, EventGatherDone, EventBuildDone, EventTerraformDone:
					r.store.ClearSticky(e.AccountID)
				}
			}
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
	if hasPlayerActionTable(b) {
		r.requestTargetFetch()
	}
}

func hasPlayerActionTable(b relay.Batch) bool {
	for _, t := range b.Tables {
		if t.Table == "player_action_state" {
			return true
		}
	}
	return false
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

// refreshDerivedLocked recomputes the derived subscription ids from the
// store, stores them, and reports whether any changed. It must be called
// with r.mu held; it reads the store, which has its own lock, so this order
// is the only one used.
func (r *Region) refreshDerivedLocked() bool {
	f := r.fetch()
	var nextB, nextP, nextR, nextS, nextT []uint64
	if f.Passive || f.Current {
		nextB = r.buildingIDsLocked()
	}
	if f.Placeables {
		nextP = r.placeableIDsLocked()
	}
	if f.Current {
		nextR = r.resourceIDsLocked()
		nextS = r.projectSiteIDsLocked()
		nextT = r.terraformIDsLocked()
	}
	changed := !slices.Equal(nextB, r.buildings) || !slices.Equal(nextP, r.placeables) || !slices.Equal(nextR, r.resources) ||
		!slices.Equal(nextS, r.sites) || !slices.Equal(nextT, r.terraforms)
	r.buildings = nextB
	r.placeables = nextP
	r.resources = nextR
	r.sites = nextS
	r.terraforms = nextT
	return changed
}

// checkDynamic resubscribes when the buildings or gathering targets the app
// needs to name or measure change. It reports whether such a resubscribe was
// triggered.
func (r *Region) checkDynamic() bool {
	changed := func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.refreshDerivedLocked()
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
	wait := reloadWait(r.lastReload, time.Now())
	if r.reloading {
		r.reloadMu.Unlock()
		return
	}
	r.reloading = true
	r.reloadMu.Unlock()
	r.reloadAfter(wait, true)
}

// scheduleReloadSoon applies a changed query set after only the debounce,
// not the reloadGap meant to pace dynamic target changes. It leaves the next
// derived-ID reload unpaced too, so rows found by this snapshot can ask for
// their building or timer rows without waiting out the gap.
func (r *Region) scheduleReloadSoon() {
	r.reloadMu.Lock()
	if r.reloading {
		r.reloadMu.Unlock()
		return
	}
	r.reloading = true
	r.reloadMu.Unlock()
	r.reloadAfter(reloadDebounce, false)
}

func (r *Region) reloadAfter(wait time.Duration, pace bool) {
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
			if pace {
				r.lastReload = time.Now()
			} else {
				r.lastReload = time.Time{}
			}
		}
		r.reloadMu.Unlock()
		if client != nil {
			client.Reload()
		}
	})
}

func (r *Region) onStatus(s relay.Status) {
	r.mu.Lock()
	if s.State != relay.StateLive && r.live {
		r.staminaStale = true
	}
	r.live = s.State == relay.StateLive
	r.mu.Unlock()
	if s.Err != nil {
		r.hub.log.Debug("relay status", "region", r.region, "state", s.State, "err", s.Err)
	}
	if s.State == relay.StateLive {
		r.hub.requestClockSync(r.port, relay.DatabaseName(r.region))
	}
}

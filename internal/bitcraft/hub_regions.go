package bitcraft

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// fetchMeta asks the relay for ports and region names without delaying the
// first connection, which starts on the documented fallback ports. It reports
// whether both came from the relay, so the caller can retry sooner.
func (h *Hub) fetchMeta() bool {
	var (
		wg      sync.WaitGroup
		ports   map[int]int
		portsOK bool
		names   map[int]string
	)
	wg.Add(2)
	go func() { defer wg.Done(); ports, portsOK = h.api.Ports(h.ctx) }()
	go func() { defer wg.Done(); names = h.api.RegionNames(h.ctx) }()
	wg.Wait()

	h.mu.Lock()
	var restart []*Region
	for region, reg := range h.regions {
		if port := ports[region]; port > 0 && port != reg.port {
			restart = append(restart, reg)
			delete(h.regions, region)
		}
	}
	for region, port := range ports {
		h.ports[region] = port
	}
	if len(names) > 0 {
		h.names = names
	}
	h.mu.Unlock()

	for _, reg := range restart {
		reg.Stop()
	}
	if len(restart) > 0 {
		h.syncRegions()
	}
	return portsOK && len(names) > 0
}

// applyAccountRegion moves an account to a new current region. The region
// left behind is kept as an asset region while it may still hold owned
// assets: either its store says so, or no snapshot has arrived to say
// otherwise yet. It reports whether the account changed. A profile result
// does not override a region the global tracker reported moments ago, as
// the profile cache can lag behind it.
func (h *Hub) applyAccountRegion(id uint64, region int, fromGlobal bool) bool {
	if region <= 0 {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.accounts {
		if h.accounts[i].EntityID != id {
			continue
		}
		acc := &h.accounts[i]
		if fromGlobal {
			if h.globalRegionAt == nil {
				h.globalRegionAt = map[uint64]time.Time{}
			}
			h.globalRegionAt[id] = time.Now()
		} else if h.globalLive.Load() && acc.Region != region {
			if at, ok := h.globalRegionAt[id]; ok && time.Since(at) < 5*time.Minute {
				return false
			}
		}
		if acc.Region == region {
			if slices.Contains(acc.AssetRegions, region) {
				acc.AssetRegions = removeInt(acc.AssetRegions, region)
				return true
			}
			return false
		}
		old := acc.Region
		acc.Region = region
		acc.AssetRegions = removeInt(acc.AssetRegions, region)
		if old > 0 && old != region {
			keep := true
			if reg := h.regions[old]; reg != nil {
				f := h.fetchOptions()
				keep = !reg.Synced() || !f.Passive || !f.Placeables || hasActiveAssets(reg.Store(), id)
			}
			if keep {
				acc.AssetRegions = appendUniqueInt(acc.AssetRegions, old)
			}
		}
		return true
	}
	return false
}

// updateAccountRegion applies a region reported by the global tracker and
// reconnects to the regions the account now needs.
func (h *Hub) updateAccountRegion(id uint64, region int) {
	if !h.applyAccountRegion(id, region, true) {
		return
	}
	h.syncRegions()
	h.persistAccounts(h.Accounts())
}

// pruneAssetRegions drops region from an account's asset regions once the
// region's store holds nothing owned by the account any more, or the
// account is back in that region. Callers only call it against a synced
// store whose derived rows have been asked for.
func (h *Hub) pruneAssetRegions(region int, st *Store) {
	// A hidden group is no longer subscribed, so its empty store says
	// nothing about owned assets; keep the regions until both are back.
	if f := h.fetchOptions(); !f.Passive || !f.Placeables {
		return
	}
	if st == nil || region <= 0 {
		return
	}
	h.mu.Lock()
	changed := false
	for i := range h.accounts {
		acc := &h.accounts[i]
		if !slices.Contains(acc.AssetRegions, region) {
			continue
		}
		if acc.Region == region || !hasActiveAssets(st, acc.EntityID) {
			acc.AssetRegions = removeInt(acc.AssetRegions, region)
			changed = true
		}
	}
	var accounts []Account
	if changed {
		accounts = append([]Account(nil), h.accounts...)
	}
	h.mu.Unlock()
	if changed {
		h.syncRegions()
		h.persistAccounts(accounts)
	}
}

// hasActiveAssets reports whether a store holds assets owned by the account
// that are still worth watching: passive crafts, and placeables with a
// growth timer pending.
func hasActiveAssets(st *Store, owner uint64) bool {
	if st == nil {
		return false
	}
	if len(st.RowsWhere("passive_craft_state", "owner_entity_id", owner)) > 0 {
		return true
	}
	timers := map[uint64]bool{}
	for _, row := range st.Rows("placeable_growth_timer") {
		if id, ok := relay.ToUint64(row["entity_id"]); ok {
			timers[id] = true
		}
	}
	for _, row := range st.RowsWhere("placeable_state", "owner_entity_id", owner) {
		if id, ok := relay.ToUint64(row["entity_id"]); ok && timers[id] {
			return true
		}
	}
	return false
}

func removeInt(list []int, v int) []int {
	out := make([]int, 0, len(list))
	for _, x := range list {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}

func appendUniqueInt(list []int, v int) []int {
	if slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}

func (h *Hub) refreshProfiles() {
	if h.ctx == nil {
		return
	}
	accounts := h.Accounts()
	changed := false
	for _, a := range accounts {
		ctx, cancel := context.WithTimeout(h.ctx, 20*time.Second)
		p, err := h.api.Profile(ctx, ID(a.EntityID))
		cancel()
		if err != nil || p.EntityID == 0 {
			continue
		}
		h.mu.Lock()
		for i := range h.accounts {
			if h.accounts[i].EntityID != a.EntityID {
				continue
			}
			if h.accounts[i].Username != p.Username {
				h.accounts[i].Username = p.Username
				changed = true
			}
		}
		h.mu.Unlock()
		if h.applyAccountRegion(a.EntityID, p.Region, false) {
			changed = true
		}
	}
	if changed {
		h.syncRegions()
		h.persistAccounts(h.Accounts())
	}
}

// profileLoop refreshes names and regions rarely: they change now and then,
// and every check is an HTTP request to the community relay.
func (h *Hub) profileLoop() {
	t := time.NewTicker(30 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
			h.refreshProfiles()
		}
	}
}

func (h *Hub) syncRegions() {
	f := h.fetchOptions()
	type update struct {
		reg      *Region
		accounts []Account
		live     map[uint64]bool
	}
	h.mu.Lock()
	desired := map[int][]Account{}
	liveByRegion := map[int]map[uint64]bool{}
	ids := make([]uint64, 0, len(h.accounts))
	for _, a := range h.accounts {
		ids = append(ids, a.EntityID)
		desired[a.Region] = append(desired[a.Region], a)
		m := liveByRegion[a.Region]
		if m == nil {
			m = map[uint64]bool{}
			liveByRegion[a.Region] = m
		}
		m[a.EntityID] = true
		if !f.Passive && !f.Placeables {
			continue
		}
		for _, ar := range a.AssetRegions {
			if ar <= 0 || ar == a.Region {
				continue
			}
			if liveByRegion[ar] == nil {
				liveByRegion[ar] = map[uint64]bool{}
			}
			found := false
			for _, d := range desired[ar] {
				if d.EntityID == a.EntityID {
					found = true
					break
				}
			}
			if !found {
				desired[ar] = append(desired[ar], a)
			}
		}
	}
	var stop []*Region
	var updates []update
	var start []*Region
	for region, reg := range h.regions {
		if _, ok := desired[region]; !ok {
			stop = append(stop, reg)
			delete(h.regions, region)
		}
	}
	for region, accounts := range desired {
		if reg := h.regions[region]; reg != nil {
			updates = append(updates, update{reg: reg, accounts: accounts, live: liveByRegion[region]})
			continue
		}
		port := h.ports[region]
		if port == 0 {
			port = 3000 + region
		}
		reg := newRegion(h, region, port, accounts, liveByRegion[region])
		h.regions[region] = reg
		start = append(start, reg)
	}
	h.mu.Unlock()

	if h.global != nil {
		h.global.setAccounts(ids)
	}
	for _, reg := range stop {
		reg.Stop()
	}
	for _, u := range updates {
		u.reg.SetAccounts(u.accounts, u.live)
	}
	for _, reg := range start {
		go reg.Run()
	}
}

func (h *Hub) metaLoop(ok bool) {
	delay := 6 * time.Hour
	if !ok {
		delay = time.Minute
	}
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-time.After(delay):
			if h.fetchMeta() {
				delay = 6 * time.Hour
			} else {
				delay = retryDelay(delay)
			}
		}
	}
}

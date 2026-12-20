package bitcraft

import (
	"encoding/hex"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// globalTracker follows where tracked players are: the global database maps
// each player entity to an identity (user_state) and each identity to its
// current region (user_region_state). A snapshot after any reconnect carries
// the current region, so a move made while disconnected is still picked up.
type globalTracker struct {
	hub *Hub

	mu         sync.Mutex
	ids        []uint64
	identities map[uint64]string // entity id -> identity, "0x" + 64 hex
	client     *relay.Client
}

const globalSubscribeURL = "wss://relay.bitcraftsync.app:3000/v1/database/idc-global/subscribe?compression=None"

// setAccounts replaces the tracked players and resubscribes when the set
// changed.
func (g *globalTracker) setAccounts(ids []uint64) {
	g.mu.Lock()
	next := append([]uint64(nil), ids...)
	sort.Slice(next, func(i, j int) bool { return next[i] < next[j] })
	changed := !slices.Equal(g.ids, next)
	g.ids = next
	for id := range g.identities {
		if !slices.Contains(next, id) {
			delete(g.identities, id)
		}
	}
	client := g.client
	g.mu.Unlock()
	if changed && client != nil {
		client.Reload()
	}
}

func (g *globalTracker) queries() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	q := []string{"SELECT * FROM translation_corrections"}
	if len(g.ids) == 0 {
		return q
	}
	q = append(q, "SELECT * FROM user_state WHERE "+idCondition("entity_id", g.ids))
	seen := map[string]bool{}
	for _, id := range g.ids {
		ident, ok := g.identities[id]
		if !ok || seen[ident] {
			continue
		}
		seen[ident] = true
		q = append(q, "SELECT * FROM user_region_state WHERE identity = "+ident)
	}
	return q
}

// handle folds one live batch into the tracker. handleSnapshot replaces the
// remote translation corrections instead of merging into them.
func (g *globalTracker) handle(b relay.Batch) { g.handleBatch(b, false) }

func (g *globalTracker) handleSnapshot(b relay.Batch) { g.handleBatch(b, true) }

// handleBatch folds one batch into the tracker. A newly learned identity needs
// a resubscribe so its region row is asked for; regions are applied after the
// lock is released because applying one resubscribes through the hub.
func (g *globalTracker) handleBatch(b relay.Batch, snapshot bool) {
	changedIdentity := false
	changedText := false
	regions := map[uint64]int{}

	g.mu.Lock()
	for _, t := range b.Tables {
		switch t.Table {
		case "translation_corrections":
			if g.hub != nil && g.hub.applyTranslationCorrections(t, snapshot) {
				changedText = true
			}
		case "user_state":
			for _, row := range t.Inserts {
				id, ok := relay.ToUint64(row["entity_id"])
				if !ok || !slices.Contains(g.ids, id) {
					continue
				}
				ident, ok := identityString(row["identity"])
				if !ok {
					continue
				}
				if g.identities[id] != ident {
					g.identities[id] = ident
					changedIdentity = true
				}
			}
			// A region transfer deletes and reinserts user_state, so a delete
			// alone must not forget the identity: the region update that
			// follows is matched through it. setAccounts drops identities
			// of accounts no longer tracked.
		case "user_region_state":
			for _, row := range t.Inserts {
				ident, ok := identityString(row["identity"])
				if !ok {
					continue
				}
				region, ok := relay.ToInt(row["region_id"])
				if !ok || region <= 0 {
					continue
				}
				for id, known := range g.identities {
					if known == ident {
						regions[id] = region
					}
				}
			}
		}
	}
	client := g.client
	g.mu.Unlock()

	if changedIdentity && client != nil {
		client.Reload()
	}
	for id, region := range regions {
		g.hub.updateAccountRegion(id, region)
	}
	if changedText && g.hub != nil {
		g.hub.rebuildStatic()
	}
}

// identityString reads a SpacetimeDB identity value and returns it as
// "0x" followed by 64 lowercase hex digits.
func identityString(v any) (string, bool) {
	var s string
	switch x := v.(type) {
	case map[string]any:
		raw, ok := x["__identity__"].(string)
		if !ok {
			return "", false
		}
		s = raw
	case string:
		s = x
	case []any:
		// Transaction inserts encode Identity as a one-element array of its
		// hex string; snapshots use the __identity__ object above.
		if len(x) != 1 {
			return "", false
		}
		inner, ok := x[0].(string)
		if !ok {
			return "", false
		}
		s = inner
	default:
		return "", false
	}
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "0x")
	if len(s) != 64 {
		return "", false
	}
	if _, err := hex.DecodeString(s); err != nil {
		return "", false
	}
	return "0x" + s, true
}

// globalRun keeps the global subscription alive.
func (h *Hub) globalRun() {
	if h.ctx == nil || h.global == nil {
		return
	}
	schema := relay.LoadSchema(h.ctx, h.api.HTTP,
		"https://relay.bitcraftsync.app:3000", h.cacheDir, "idc-global", h.log)
	client := relay.NewClient(0, globalSubscribeURL, schema, h.global.queries,
		h.log.With("global", true))
	client.OnSnapshot = func(b relay.Batch) { Guard(h.log, "global snapshot", func() { h.global.handleSnapshot(b) }) }
	client.OnUpdate = func(b relay.Batch) { Guard(h.log, "global update", func() { h.global.handle(b) }) }
	client.OnStatus = func(s relay.Status) { Guard(h.log, "global status", func() { h.onGlobalStatus(s) }) }
	h.global.mu.Lock()
	h.global.client = client
	h.global.mu.Unlock()
	h.log.Debug("global subscribe", "accounts", h.global.accountIDs())
	client.Run(h.ctx)
}

func (h *Hub) onGlobalStatus(s relay.Status) {
	h.globalLive.Store(s.State == relay.StateLive)
	if s.Err != nil {
		h.log.Debug("global status", "state", s.State, "err", s.Err)
	}
	if s.State == relay.StateLive {
		h.requestClockSync(3000, "idc-global")
	}
}

// accountIDs returns a copy of the tracked entity ids.
func (g *globalTracker) accountIDs() []uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]uint64(nil), g.ids...)
}

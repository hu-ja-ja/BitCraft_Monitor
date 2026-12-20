package bitcraft

import (
	"context"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

const (
	targetFetchDebounce = 250 * time.Millisecond
	targetFetchTimeout  = 10 * time.Second
)

// targetFetchState coalesces on-demand fetches for missing work target rows.
type targetFetchState struct {
	mu      sync.Mutex
	timer   *time.Timer
	running bool
	pending bool
}

// requestTargetFetch schedules a short-lived query for the current work
// target's rows when the paced region subscription has not delivered them yet.
func (r *Region) requestTargetFetch() {
	if r == nil || r.ctx == nil || r.ctx.Err() != nil || len(r.missingTargetQueries()) == 0 {
		return
	}
	r.target.mu.Lock()
	defer r.target.mu.Unlock()
	if r.target.running {
		r.target.pending = true
		return
	}
	if r.target.timer != nil {
		return
	}
	r.target.timer = time.AfterFunc(targetFetchDebounce, r.runTargetFetch)
}

func (r *Region) runTargetFetch() {
	r.target.mu.Lock()
	r.target.timer = nil
	if r.ctx.Err() != nil || r.target.running {
		r.target.mu.Unlock()
		return
	}
	r.target.running = true
	r.target.mu.Unlock()

	queries := r.missingTargetQueries()
	if len(queries) > 0 {
		fetch := r.targetFetch
		if fetch == nil {
			fetch = relay.FetchSnapshot
		}
		epoch, seq := r.store.targetFetchToken()
		ctx, cancel := context.WithTimeout(r.ctx, targetFetchTimeout)
		batch, err := fetch(ctx, websocketURL(r.region, r.port, false), queries)
		cancel()
		if err != nil {
			if r.hub != nil && r.hub.log != nil {
				r.hub.log.Debug("target fetch", "region", r.region, "err", err)
			}
		} else if r.ctx.Err() == nil {
			if !r.store.mergeTargetRows(batch, epoch, seq) {
				// A snapshot replaced the cache while fetching. The
				// pending flag schedules a fresh fetch for what is still
				// missing.
				r.requestTargetFetch()
			} else {
				for _, e := range r.store.stickyEntries() {
					if !workTargetPresent(r.store, e.account, e.work.row, e.work.project) {
						r.store.ClearSticky(e.account)
					}
				}
			}
		}
	}

	r.target.mu.Lock()
	r.target.running = false
	again := r.target.pending
	r.target.pending = false
	r.target.mu.Unlock()
	if again {
		r.requestTargetFetch()
	}
}

// missingTargetQueries lists the work target rows the current or paused actions
// need but the store does not have yet.
func (r *Region) missingTargetQueries() []string {
	if !r.fetch().Current {
		return nil
	}
	st := r.store
	byEntity := map[uint64][]relay.Row{}
	for _, row := range st.Rows("player_action_state") {
		if id, ok := actionRowEntity(row); ok {
			byEntity[id] = append(byEntity[id], row)
		}
	}
	type targetWork struct {
		row     relay.Row
		project uint64
	}
	var work []targetWork
	for _, rows := range byEntity {
		row := selectActionRow(rows)
		if row == nil {
			continue
		}
		if actionType, _ := relay.EnumIndex(row["action_type"]); isWorkAction(actionType) {
			work = append(work, targetWork{row: row})
		}
	}
	for _, e := range st.stickyEntries() {
		work = append(work, targetWork{row: e.work.row, project: e.work.project})
	}

	seen := map[string]bool{}
	for _, w := range work {
		row := w.row
		actionType, _ := relay.EnumIndex(row["action_type"])
		switch actionType {
		case ActionExtract:
			target, ok := actionTarget(row)
			if !ok {
				continue
			}
			id := strconv.FormatUint(target, 10)
			if _, ok := st.Row("resource_state", target); !ok {
				seen["SELECT * FROM resource_state WHERE entity_id = "+id] = true
			}
			if _, ok := st.Row("resource_health_state", target); !ok {
				seen["SELECT * FROM resource_health_state WHERE entity_id = "+id] = true
			}
		case ActionBuild:
			target, ok := actionTarget(row)
			if !ok {
				continue
			}
			if _, ok := st.Row("project_site_state", target); !ok {
				seen["SELECT * FROM project_site_state WHERE entity_id = "+strconv.FormatUint(target, 10)] = true
			}
		case ActionTerraform:
			target, ok := actionTarget(row)
			if !ok {
				continue
			}
			if _, ok := st.Row("terraform_progress_state", target); !ok {
				seen["SELECT * FROM terraform_progress_state WHERE entity_id = "+strconv.FormatUint(target, 10)] = true
			}
		case ActionCraft:
			owner, building, recipe, ok := craftRowTarget(row)
			if !ok {
				continue
			}
			if _, ok := resolveCraftProjectFor(st, owner, building, recipe, w.project); !ok {
				seen["SELECT * FROM progressive_action_state WHERE building_entity_id = "+strconv.FormatUint(building, 10)] = true
			}
		}
	}
	queries := make([]string, 0, len(seen))
	for q := range seen {
		queries = append(queries, q)
	}
	sort.Strings(queries)
	return queries
}

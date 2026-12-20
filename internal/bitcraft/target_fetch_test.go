package bitcraft

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func targetTestRegion(t *testing.T, s *Store) (*Hub, *Region) {
	t.Helper()
	h := testHub([]Account{{EntityID: 7, Username: "X", Region: 12}})
	t.Cleanup(h.cancel)
	r := newRegion(h, 12, 3012, []Account{{EntityID: 7, Region: 12}}, map[uint64]bool{7: true})
	r.store = s
	return h, r
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func buildActionStore() *Store {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "mobile_entity_state", Inserts: []relay.Row{row(
			"entity_id", 7, "location_x", json.Number("1"), "location_z", json.Number("2"), "is_walking", false,
		)}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(ActionBuild), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("700")},
		)}},
	}})
	return s
}

func buildView(s *Store) *CurrentAction {
	static := &Static{Constructions: map[int]Construction{500: {Name: "Wall", Actions: 50}}}
	return BuildAccountView(Account{EntityID: 7, Username: "X"}, s, static, "", time.Now()).Current
}

func TestMissingTargetQueries(t *testing.T) {
	cases := []struct {
		name  string
		table relay.TableUpdate
		want  []string
	}{
		{
			"build",
			relay.TableUpdate{Table: "player_action_state", Inserts: []relay.Row{row(
				"auto_id", 1, "entity_id", 7, "action_type", enum(ActionBuild), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("700")},
			)}},
			[]string{"SELECT * FROM project_site_state WHERE entity_id = 700"},
		},
		{
			"gather",
			relay.TableUpdate{Table: "player_action_state", Inserts: []relay.Row{row(
				"auto_id", 1, "entity_id", 7, "action_type", enum(ActionExtract), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("901")},
			)}},
			[]string{
				"SELECT * FROM resource_health_state WHERE entity_id = 901",
				"SELECT * FROM resource_state WHERE entity_id = 901",
			},
		},
		{
			"craft",
			relay.TableUpdate{Table: "player_action_state", Inserts: []relay.Row{row(
				"auto_id", 1, "entity_id", 7, "action_type", enum(ActionCraft), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("900")},
				"recipe_id", []any{json.Number("0"), json.Number("5")},
			)}},
			[]string{"SELECT * FROM progressive_action_state WHERE building_entity_id = 900"},
		},
		{
			"terraform",
			relay.TableUpdate{Table: "player_action_state", Inserts: []relay.Row{row(
				"auto_id", 1, "entity_id", 7, "action_type", enum(ActionTerraform), "layer", enum(0),
				"target", []any{json.Number("0"), json.Number("800")},
				"recipe_id", []any{json.Number("0"), json.Number("7")},
			)}},
			[]string{"SELECT * FROM terraform_progress_state WHERE entity_id = 800"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := NewStore()
			s.Replace(relay.Batch{Tables: []relay.TableUpdate{tc.table}})
			_, r := targetTestRegion(t, s)
			got := r.missingTargetQueries()
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Fatalf("missing queries = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTargetFetchFillsActiveProgress(t *testing.T) {
	s := buildActionStore()
	h, r := targetTestRegion(t, s)
	var calls atomic.Int32
	var queries atomic.Value
	r.targetFetch = func(ctx context.Context, url string, qs []string) (relay.Batch, error) {
		calls.Add(1)
		queries.Store(append([]string(nil), qs...))
		return relay.Batch{Tables: []relay.TableUpdate{{
			Table: "project_site_state",
			Inserts: []relay.Row{row(
				"entity_id", 700, "construction_recipe_id", 500, "progress", 30,
			)},
		}}}, nil
	}
	var notified atomic.Int32
	h.SetNotify(func([]Event) { notified.Add(1) })

	if c := buildView(s); c == nil || c.Max != 0 {
		t.Fatalf("initial build action = %+v, want missing max", c)
	}
	r.onSnapshot(relay.Batch{Tables: []relay.TableUpdate{
		{Table: "player_state", Inserts: []relay.Row{row("entity_id", 7, "signed_in", true)}},
		{Table: "player_action_state", Inserts: []relay.Row{row(
			"auto_id", 1, "entity_id", 7, "action_type", enum(ActionBuild), "layer", enum(0),
			"target", []any{json.Number("0"), json.Number("700")},
		)}},
	}})
	waitFor(t, "fetched project site", func() bool {
		_, ok := s.Row("project_site_state", 700)
		return ok
	})
	if calls.Load() != 1 {
		t.Fatalf("target fetches = %d, want 1", calls.Load())
	}
	if got, _ := queries.Load().([]string); len(got) != 1 || got[0] != "SELECT * FROM project_site_state WHERE entity_id = 700" {
		t.Fatalf("target queries = %v", got)
	}
	if c := buildView(s); c == nil || c.Value != 30 || c.Max != 50 {
		t.Fatalf("build action after target fetch = %+v", c)
	}
	if notified.Load() != 0 {
		t.Fatalf("target fetch sent %d notifications", notified.Load())
	}
}

func TestTargetFetchForPausedWork(t *testing.T) {
	s := buildActionStore()
	_, r := targetTestRegion(t, s)
	pauseStickyAction(s, 7, 1)
	if c := buildView(s); c == nil || c.Max != 0 {
		t.Fatalf("paused build before fetch = %+v", c)
	}
	if q := r.missingTargetQueries(); len(q) != 1 {
		t.Fatalf("paused missing queries = %v", q)
	}
	r.targetFetch = func(ctx context.Context, url string, qs []string) (relay.Batch, error) {
		return relay.Batch{Tables: []relay.TableUpdate{{
			Table: "project_site_state",
			Inserts: []relay.Row{row(
				"entity_id", 700, "construction_recipe_id", 500, "progress", 20,
			)},
		}}}, nil
	}
	r.requestTargetFetch()
	waitFor(t, "paused work target rows", func() bool {
		_, ok := s.Row("project_site_state", 700)
		return ok
	})
	if c := buildView(s); c == nil || c.Value != 20 || c.Max != 50 {
		t.Fatalf("paused build after fetch = %+v", c)
	}
	if _, ok := s.StickyAction(7); !ok {
		t.Fatal("target fetch cleared sticky work")
	}
}

func TestTargetFetchEmptyClearsPausedWork(t *testing.T) {
	s := buildActionStore()
	_, r := targetTestRegion(t, s)
	pauseStickyAction(s, 7, 1)
	called := make(chan struct{}, 1)
	r.targetFetch = func(ctx context.Context, url string, qs []string) (relay.Batch, error) {
		called <- struct{}{}
		return relay.Batch{}, nil
	}
	r.requestTargetFetch()
	select {
	case <-called:
	case <-time.After(3 * time.Second):
		t.Fatal("target fetch did not run")
	}
	waitFor(t, "empty target fetch to clear sticky", func() bool {
		_, ok := s.StickyAction(7)
		return !ok
	})
	if c := buildView(s); c != nil {
		t.Fatalf("empty target fetch left paused work: %+v", c)
	}
}

func TestTargetFetchCoalescesRapidTargetChanges(t *testing.T) {
	s := buildActionStore()
	_, r := targetTestRegion(t, s)
	var calls atomic.Int32
	var got atomic.Value
	r.targetFetch = func(ctx context.Context, url string, qs []string) (relay.Batch, error) {
		calls.Add(1)
		got.Store(append([]string(nil), qs...))
		return relay.Batch{Tables: []relay.TableUpdate{{
			Table: "project_site_state",
			Inserts: []relay.Row{row(
				"entity_id", 701, "construction_recipe_id", 500, "progress", 40,
			)},
		}}}, nil
	}
	r.requestTargetFetch()
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "player_action_state", Inserts: []relay.Row{row(
		"auto_id", 1, "entity_id", 7, "action_type", enum(ActionBuild), "layer", enum(0),
		"target", []any{json.Number("0"), json.Number("701")},
	)}}}})
	r.requestTargetFetch()
	waitFor(t, "coalesced target fetch", func() bool {
		_, ok := s.Row("project_site_state", 701)
		return ok
	})
	if calls.Load() != 1 {
		t.Fatalf("target fetches = %d, want coalesced into 1", calls.Load())
	}
	qs, _ := got.Load().([]string)
	if len(qs) != 1 || !strings.Contains(qs[0], "entity_id = 701") {
		t.Fatalf("coalesced queries = %v, want latest target 701", qs)
	}
}

func TestTargetMergeIgnoresNewerRowsAndSnapshots(t *testing.T) {
	s := buildActionStore()
	site := func(progress int) relay.Batch {
		return relay.Batch{Tables: []relay.TableUpdate{{
			Table: "project_site_state",
			Inserts: []relay.Row{row(
				"entity_id", 700, "construction_recipe_id", 500, "progress", progress,
			)},
		}}}
	}
	s.Apply(site(10))
	epoch, seq := s.targetFetchToken()
	s.Apply(site(20))
	if !s.mergeTargetRows(site(15), epoch, seq) {
		t.Fatal("merge rejected a store with the same epoch")
	}
	if row, _ := s.Row("project_site_state", 700); row == nil {
		t.Fatal("target row missing")
	} else if progress, _ := relay.ToInt(row["progress"]); progress != 20 {
		t.Fatalf("progress = %d, want the newer 20", progress)
	}

	// A row deleted while the fetch was running must not be resurrected from
	// the stale snapshot.
	epoch, seq = s.targetFetchToken()
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "project_site_state", Deletes: []uint64{700}}}})
	if !s.mergeTargetRows(site(20), epoch, seq) {
		t.Fatal("delete merge rejected same epoch")
	}
	if _, ok := s.Row("project_site_state", 700); ok {
		t.Fatal("stale target merge resurrected a deleted row")
	}

	// A full snapshot replacement discards the fetch entirely.
	epoch, seq = s.targetFetchToken()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{{
		Table: "project_site_state",
		Inserts: []relay.Row{row(
			"entity_id", 700, "construction_recipe_id", 500, "progress", 50,
		)},
	}}})
	if s.mergeTargetRows(site(99), epoch, seq) {
		t.Fatal("merge accepted a fetch from before the snapshot replacement")
	}
	if row, _ := s.Row("project_site_state", 700); row == nil {
		t.Fatal("snapshot target row missing")
	} else if progress, _ := relay.ToInt(row["progress"]); progress != 50 {
		t.Fatalf("progress = %d, want snapshot value 50", progress)
	}
}

func TestTargetFetchQueuesWhileRunning(t *testing.T) {
	s := buildActionStore()
	_, r := targetTestRegion(t, s)
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	r.targetFetch = func(ctx context.Context, url string, qs []string) (relay.Batch, error) {
		n := calls.Add(1)
		if n == 1 {
			close(started)
			<-release
			return relay.Batch{Tables: []relay.TableUpdate{{
				Table:   "project_site_state",
				Inserts: []relay.Row{row("entity_id", 700, "construction_recipe_id", 500, "progress", 10)},
			}}}, nil
		}
		return relay.Batch{Tables: []relay.TableUpdate{{
			Table:   "project_site_state",
			Inserts: []relay.Row{row("entity_id", 701, "construction_recipe_id", 500, "progress", 40)},
		}}}, nil
	}
	r.requestTargetFetch()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("first target fetch did not start")
	}
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "player_action_state", Inserts: []relay.Row{row(
		"auto_id", 1, "entity_id", 7, "action_type", enum(ActionBuild), "layer", enum(0),
		"target", []any{json.Number("0"), json.Number("701")},
	)}}}})
	r.requestTargetFetch()
	close(release)
	waitFor(t, "queued target fetch", func() bool {
		_, ok := s.Row("project_site_state", 701)
		return ok
	})
	if calls.Load() != 2 {
		t.Fatalf("target fetches = %d, want 2", calls.Load())
	}
}

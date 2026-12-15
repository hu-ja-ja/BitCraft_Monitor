package bitcraft

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func row(kv ...any) relay.Row {
	r := relay.Row{}
	for i := 0; i+1 < len(kv); i += 2 {
		r[kv[i].(string)] = kv[i+1]
	}
	return r
}

func num(s string) json.Number { return json.Number(s) }

func TestLastCraftUsesTransactionTime(t *testing.T) {
	s := NewStore()
	at := time.Unix(1000, 0)
	s.Apply(relay.Batch{At: at, Tables: []relay.TableUpdate{{
		Table: "player_action_state",
		Inserts: []relay.Row{row("auto_id", 3, "entity_id", 7, "target", []any{json.Number("0"), json.Number("900")},
			"recipe_id", []any{json.Number("0"), json.Number("5")}, "action_type", enum(20), "layer", enum(0))},
	}}})
	_, _, got, ok := s.LastCraft(7)
	if !ok || !got.Equal(at) {
		t.Fatalf("LastCraft = %v %v, want %v", got, ok, at)
	}
}

func TestStoreApply(t *testing.T) {
	s := NewStore()
	s.Replace(relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "stamina_state",
		Inserts: []relay.Row{row("entity_id", num("7"), "stamina", num("10"))},
	}}})
	batch := relay.Batch{Tables: []relay.TableUpdate{{
		Table:   "stamina_state",
		Deletes: []uint64{7},
		Inserts: []relay.Row{row("entity_id", num("7"), "stamina", num("20"))},
	}}}
	changes := s.Apply(batch)
	if len(changes) != 1 {
		t.Fatalf("changes = %d", len(changes))
	}
	c := changes[0]
	if c.Key != 7 || c.Before == nil || c.After == nil {
		t.Fatalf("change = %+v", c)
	}
	if v, _ := relay.ToFloat64(c.Before["stamina"]); v != 10 {
		t.Errorf("before = %v", v)
	}
	if v, _ := relay.ToFloat64(c.After["stamina"]); v != 20 {
		t.Errorf("after = %v", v)
	}
	if r, ok := s.Row("stamina_state", 7); !ok {
		t.Error("row missing")
	} else if v, _ := relay.ToFloat64(r["stamina"]); v != 20 {
		t.Errorf("stored = %v", v)
	}
	s.Apply(relay.Batch{Tables: []relay.TableUpdate{{Table: "stamina_state", Deletes: []uint64{7}}}})
	if _, ok := s.Row("stamina_state", 7); ok {
		t.Error("row not deleted")
	}
}

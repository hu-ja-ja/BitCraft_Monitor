package bitcraft

import (
	"encoding/json"
	"testing"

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

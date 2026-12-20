package relay

import (
	"encoding/json"
	"testing"
)

func TestDecodeUpdate(t *testing.T) {
	raw := json.RawMessage(`{"tables":[
		{"table_name":"stamina_state","updates":[{
			"deletes":["[1008806316829595884,[1797093991152550],260.5]"],
			"inserts":["{\"entity_id\":1008806316829595884,\"last_stamina_decrease_timestamp\":{\"__timestamp_micros_since_unix_epoch__\":1797093991152550},\"stamina\":274.48007}"]
		}]},
		{"table_name":"player_state","updates":[{
			"deletes":["[{\"location\":{\"x\":1,\"z\":2,\"dimension\":1},\"location_type\":[2,{}]},1008806316829595884,1,2,3,4,true,0]"],
			"inserts":[]
		}]}
	]}`)
	schema := &Schema{PK: map[string]int{"stamina_state": 0, "player_state": 1}}
	tables, err := decodeTableUpdates(raw, schema)
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 2 {
		t.Fatalf("tables = %d", len(tables))
	}
	st := tables[0]
	if st.Table != "stamina_state" || len(st.Inserts) != 1 || len(st.Deletes) != 1 {
		t.Fatalf("stamina update = %+v", st)
	}
	if st.Deletes[0] != 1008806316829595884 {
		t.Errorf("delete key = %d", st.Deletes[0])
	}
	row := st.Inserts[0]
	if id, _ := ToUint64(row["entity_id"]); id != 1008806316829595884 {
		t.Errorf("entity id = %v", row["entity_id"])
	}
	if v, _ := ToFloat64(row["stamina"]); v != 274.48007 {
		t.Errorf("stamina = %v", v)
	}
	if ts, _ := TimestampMicros(row["last_stamina_decrease_timestamp"]); ts != 1797093991152550 {
		t.Errorf("timestamp = %v", ts)
	}
	if len(tables[1].Deletes) != 1 || tables[1].Deletes[0] != 1008806316829595884 {
		t.Errorf("player_state delete = %+v", tables[1].Deletes)
	}
}

func TestPositionalInsert(t *testing.T) {
	raw := json.RawMessage(`{"tables":[{"table_name":"stamina_state","updates":[{
		"deletes":[],
		"inserts":["[1008806316829595884,[1797093991152550],54.2]"]
	}]}]}`)
	schema := &Schema{
		PK: map[string]int{"stamina_state": 0},
		Columns: map[string][]string{
			"stamina_state": {"entity_id", "last_stamina_decrease_timestamp", "stamina"},
		},
	}
	tables, err := decodeTableUpdates(raw, schema)
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 1 || len(tables[0].Inserts) != 1 {
		t.Fatalf("tables = %+v", tables)
	}
	row := tables[0].Inserts[0]
	if id, _ := ToUint64(row["entity_id"]); id != 1008806316829595884 {
		t.Errorf("entity = %v", row["entity_id"])
	}
	if v, _ := ToFloat64(row["stamina"]); v != 54.2 {
		t.Errorf("stamina = %v", v)
	}
	if ts, _ := TimestampMicros(row["last_stamina_decrease_timestamp"]); ts != 1797093991152550 {
		t.Errorf("timestamp = %v", ts)
	}
}

// Live translation updates arrive as positional arrays, and the schema
// endpoint may be unavailable, so the fallback columns must decode them.
func TestFallbackSchemaDecodesTranslationCorrections(t *testing.T) {
	raw := json.RawMessage(`{"tables":[{"table_name":"translation_corrections","updates":[{
		"deletes":["[1]"],
		"inserts":["[1,23633,0,\"jp\",\"失われし建築パワー\"]"]
	}]}]}`)
	tables, err := decodeTableUpdates(raw, fallbackSchema())
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 1 {
		t.Fatalf("tables = %+v", tables)
	}
	tu := tables[0]
	if len(tu.Deletes) != 1 || tu.Deletes[0] != 1 {
		t.Fatalf("deletes = %v", tu.Deletes)
	}
	if len(tu.Inserts) != 1 {
		t.Fatalf("inserts = %v", tu.Inserts)
	}
	row := tu.Inserts[0]
	if id, ok := ToUint64(row["id"]); !ok || id != 1 {
		t.Errorf("id = %v", row["id"])
	}
	if index, ok := ToInt(row["string_index"]); !ok || index != 23633 {
		t.Errorf("string_index = %v", row["string_index"])
	}
	if row["lang"] != "jp" || row["translation"] != "失われし建築パワー" {
		t.Errorf("row = %v", row)
	}
}

func TestEnumAndNumbers(t *testing.T) {
	v := json.Number("1008806316829595884")
	if n, ok := ToUint64(v); !ok || n != 1008806316829595884 {
		t.Fatalf("uint64 = %d %v", n, ok)
	}
	if idx, ok := EnumIndex([]any{json.Number("2"), map[string]any{}}); !ok || idx != 2 {
		t.Fatalf("enum = %d %v", idx, ok)
	}
	if ts, ok := TimestampMicros(map[string]any{"__timestamp_micros_since_unix_epoch__": json.Number("1797093991152550")}); !ok || ts != 1797093991152550 {
		t.Fatalf("timestamp = %d %v", ts, ok)
	}
}

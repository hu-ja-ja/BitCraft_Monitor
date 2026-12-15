// Package relay speaks the read-only SpacetimeDB JSON protocol used by the
// BitCraftSync mirror.
package relay

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// Row is one decoded table row. Numbers are json.Number values so that
// 64-bit entity ids keep every digit.
type Row map[string]any

// TableUpdate is one table's changes in a transaction. Deletes carry only the
// primary key, while Inserts carry the whole row.
type TableUpdate struct {
	Table   string
	Inserts []Row
	Deletes []uint64
}

// Batch is a database update or a subscription snapshot. At is the server's
// transaction time for a live update, and zero for a snapshot.
type Batch struct {
	Tables []TableUpdate
	At     time.Time
}

// RowID reads a row's entity_id.
func RowID(row Row) (uint64, bool) {
	return ToUint64(row["entity_id"])
}

// ToUint64 reads a number or numeric string as uint64.
func ToUint64(v any) (uint64, bool) {
	switch x := v.(type) {
	case json.Number:
		n, err := x.Int64()
		if err != nil || n < 0 {
			if u, err := strconv.ParseUint(x.String(), 10, 64); err == nil {
				return u, true
			}
			return 0, false
		}
		return uint64(n), true
	case float64:
		if x < 0 {
			return 0, false
		}
		return uint64(x), true
	case int:
		if x < 0 {
			return 0, false
		}
		return uint64(x), true
	case int64:
		if x < 0 {
			return 0, false
		}
		return uint64(x), true
	case uint64:
		return x, true
	case string:
		var u uint64
		if _, err := fmt.Sscan(x, &u); err == nil {
			return u, true
		}
	}
	return 0, false
}

// ToFloat64 reads a number as float64.
func ToFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint64:
		return float64(x), true
	case string:
		var f float64
		if _, err := fmt.Sscan(x, &f); err == nil {
			return f, true
		}
	}
	return 0, false
}

// ToInt reads an integer.
func ToInt(v any) (int, bool) {
	switch x := v.(type) {
	case json.Number:
		n, err := x.Int64()
		return int(n), err == nil
	case float64:
		return int(x), true
	case int:
		return x, true
	case int64:
		return int(x), true
	case string:
		var n int
		if _, err := fmt.Sscan(x, &n); err == nil {
			return n, true
		}
	}
	return 0, false
}

// ToBool reads a boolean.
func ToBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		if x == "true" {
			return true, true
		}
		if x == "false" {
			return false, true
		}
	}
	return false, false
}

// EnumIndex reads a SpacetimeDB enum encoded as [variant, payload].
func EnumIndex(v any) (int, bool) {
	arr, ok := v.([]any)
	if !ok || len(arr) == 0 {
		return 0, false
	}
	return ToInt(arr[0])
}

// TimestampMicros reads the timestamp wrapper the JSON protocol uses.
func TimestampMicros(v any) (int64, bool) {
	switch x := v.(type) {
	case map[string]any:
		n, ok := x["__timestamp_micros_since_unix_epoch__"]
		if !ok {
			return 0, false
		}
		u, ok := ToUint64(n)
		return int64(u), ok
	case json.Number:
		n, err := x.Int64()
		return n, err == nil
	case []any:
		if len(x) == 1 {
			n, ok := ToUint64(x[0])
			return int64(n), ok
		}
	}
	return 0, false
}

// decodeRow parses an insert (JSON object in a JSON string) or a delete
// (positional JSON array in a JSON string).
func decodeRow(raw json.RawMessage) (any, error) {
	if len(raw) > 0 && raw[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		raw = []byte(s)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func decodeTableUpdates(raw json.RawMessage, schema *Schema) ([]TableUpdate, error) {
	var db struct {
		Tables []struct {
			TableName string `json:"table_name"`
			Updates   []struct {
				Inserts []json.RawMessage `json:"inserts"`
				Deletes []json.RawMessage `json:"deletes"`
			} `json:"updates"`
		} `json:"tables"`
	}
	if err := json.Unmarshal(raw, &db); err != nil {
		return nil, err
	}
	out := make([]TableUpdate, 0, len(db.Tables))
	for _, table := range db.Tables {
		tu := TableUpdate{Table: table.TableName}
		for _, u := range table.Updates {
			for _, raw := range u.Inserts {
				v, err := decodeRow(raw)
				if err != nil {
					return nil, fmt.Errorf("%s insert: %w", table.TableName, err)
				}
				switch x := v.(type) {
				case map[string]any:
					tu.Inserts = append(tu.Inserts, Row(x))
				case []any:
					if row, ok := rowFromArray(x, schema.ColumnNames(table.TableName)); ok {
						tu.Inserts = append(tu.Inserts, row)
					}
				}
			}
			for _, raw := range u.Deletes {
				v, err := decodeRow(raw)
				if err != nil {
					return nil, fmt.Errorf("%s delete: %w", table.TableName, err)
				}
				if id, ok := deleteKey(v, schema, table.TableName); ok {
					tu.Deletes = append(tu.Deletes, id)
				}
			}
		}
		out = append(out, tu)
	}
	return out, nil
}

func deleteKey(v any, schema *Schema, table string) (uint64, bool) {
	switch x := v.(type) {
	case map[string]any:
		return ToUint64(x["entity_id"])
	case []any:
		idx := 0
		if schema != nil {
			idx = schema.PKIndex(table)
		}
		if idx >= 0 && idx < len(x) {
			return ToUint64(x[idx])
		}
	}
	return 0, false
}

// rowFromArray turns a positional transaction insert into a named row. The
// initial subscription sends named objects, but transactions send arrays in
// the table's column order.
func rowFromArray(arr []any, columns []string) (Row, bool) {
	if len(columns) == 0 {
		return nil, false
	}
	row := make(Row, len(columns))
	for i, name := range columns {
		if i >= len(arr) {
			break
		}
		if name != "" {
			row[name] = arr[i]
		}
	}
	return row, true
}

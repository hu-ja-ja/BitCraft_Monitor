package bitcraft

import (
	"sort"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// cargoBuffID is Carrying Cargo, BitCraft's badge while a heavy load slows
// the player: its only effect reads as Movement Multiplier 0%.
const cargoBuffID = 11

// activeBuffs reads the account's active buffs and drops expired rows. The
// server keeps every buff ever seen, with a zero start timestamp once it ends.
func activeBuffs(st *Store, static *Static, id uint64, now time.Time) []ActiveBuff {
	row, ok := st.Row("active_buff_state", id)
	if !ok {
		return nil
	}
	list, ok := row["active_buffs"].([]any)
	if !ok {
		return nil
	}
	buffs := make([]ActiveBuff, 0, len(list))
	for _, raw := range list {
		fields, ok := raw.([]any)
		if !ok || len(fields) < 3 {
			continue
		}
		buffID, ok := relay.ToInt(fields[0])
		if !ok {
			continue
		}
		// Carrying Cargo only says Movement Multiplier 0%: a badge with
		// nothing under it, so it stays out of the list.
		if buffID == cargoBuffID {
			continue
		}
		start, ok := buffTimestamp(fields[1])
		if !ok || start <= 0 {
			continue
		}
		duration, ok := relay.ToInt(fields[2])
		if !ok {
			continue
		}
		desc, ok := static.Buff(buffID)
		if !ok || desc.Name == "" {
			continue
		}
		var values []float64
		if len(fields) > 3 {
			if arr, ok := fields[3].([]any); ok {
				values = make([]float64, 0, len(arr))
				for _, raw := range arr {
					if v, ok := relay.ToFloat64(raw); ok {
						values = append(values, v)
					}
				}
			}
		}
		b := ActiveBuff{ID: buffID, Name: desc.Name, Icon: desc.Icon, Beneficial: desc.Beneficial}
		for i, stat := range desc.Stats {
			value := stat.Value
			if i < len(values) {
				value = values[i]
			}
			name := static.StatName(stat.Type)
			if name == "" {
				continue
			}
			b.Stats = append(b.Stats, ActiveBuffStat{Name: name, Value: value, Percent: stat.Percent})
		}
		if duration < 0 {
			b.Persistent = true
		} else {
			end := time.Unix(start, 0).Add(time.Duration(duration) * time.Second)
			if !now.Before(end) {
				continue
			}
			b.Remaining = end.Sub(now)
		}
		buffs = append(buffs, b)
	}
	sort.SliceStable(buffs, func(i, j int) bool {
		a, b := buffs[i], buffs[j]
		if a.Beneficial != b.Beneficial {
			return a.Beneficial
		}
		if a.Persistent != b.Persistent {
			return !a.Persistent
		}
		if a.Remaining != b.Remaining {
			return a.Remaining < b.Remaining
		}
		return a.Name < b.Name
	})
	return buffs
}

// buffTimestamp reads OnlineTimestamp's integer seconds.
func buffTimestamp(v any) (int64, bool) {
	switch x := v.(type) {
	case []any:
		if len(x) > 0 {
			n, ok := relay.ToInt(x[0])
			return int64(n), ok
		}
	case map[string]any:
		n, ok := relay.ToInt(x["value"])
		return int64(n), ok
	}
	n, ok := relay.ToInt(v)
	return int64(n), ok
}

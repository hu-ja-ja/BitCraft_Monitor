package bitcraft

import "time"

// noteServerTime records the server clock from a transaction timestamp.
func (h *Hub) noteServerTime(at time.Time) {
	if at.IsZero() {
		return
	}
	h.serverOffset.Store(int64(at.Sub(time.Now())))
}

// serverNow is the current time on the game server, or the local clock until
// the first transaction timestamp arrives.
func (h *Hub) serverNow() time.Time {
	return time.Now().Add(time.Duration(h.serverOffset.Load()))
}

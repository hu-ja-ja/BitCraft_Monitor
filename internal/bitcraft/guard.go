package bitcraft

import "log/slog"

// Guard runs fn and reports a panic instead of letting it end the process: a
// bad relay row then costs one frame, not the overlay. It is not for views or
// other main-thread code, where a half-drawn frame is worse than a restart.
func Guard(log *slog.Logger, what string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Error("panic recovered", "in", what, "panic", r)
		}
	}()
	fn()
}

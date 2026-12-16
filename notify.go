package main

import (
	"errors"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

func (a *App) onEvents(events []bitcraft.Event) {
	cfg := a.cfg.Get()
	names := map[uint64]string{}
	for _, acc := range a.hub.Accounts() {
		names[acc.EntityID] = acc.Username
	}
	st := a.hub.Static()
	for _, e := range events {
		name := names[e.AccountID]
		if name == "" {
			name = strconv.FormatUint(e.AccountID, 10)
		}
		switch e.Kind {
		case bitcraft.EventStaminaFull:
			if !cfg.Notifications.Stamina || !staminaNotifyDue(e.Used, e.Max, cfg.Notifications.StaminaMinUse) {
				continue
			}
			a.notify("bc/stamina/"+strconv.FormatUint(e.AccountID, 10),
				locales.NotifyStaminaTitle(),
				locales.NotifyStaminaBody(name, fmtNum(e.Value), fmtNum(e.Max)), e.AccountID)
		case bitcraft.EventHealthChanged:
			if !a.healthAlertDue(e, cfg.Notifications.Health, cfg.Notifications.HealthMinLoss) {
				continue
			}
			a.notify("bc/health/"+strconv.FormatUint(e.AccountID, 10),
				locales.NotifyHealthTitle(),
				locales.NotifyHealthBody(name, fmtNum(e.Max-e.Value), fmtNum(e.Value), fmtNum(e.Max)), e.AccountID)
		case bitcraft.EventPassiveDone:
			if !cfg.Notifications.Passive {
				continue
			}
			building := e.BuildingName
			if building == "" {
				building = locales.StationFallback()
			}
			recipe := recipeName(st, e.RecipeID)
			id := "bc/passive/" + strconv.FormatUint(e.AccountID, 10) + "/" + strconv.Itoa(e.RecipeID)
			if e.Count > 1 {
				a.notify(id,
					locales.NotifyPassiveTitle(),
					locales.NotifyPassiveBodyMany(name, building, recipe, e.Count), e.AccountID)
			} else {
				a.notify(id,
					locales.NotifyPassiveTitle(),
					locales.NotifyPassiveBodyOne(name, building, recipe), e.AccountID)
			}
		case bitcraft.EventPlaceableGrown:
			if !cfg.Notifications.Placeable {
				continue
			}
			placeable := placeableName(st, e.PlaceableID)
			id := "bc/placeable/" + strconv.FormatUint(e.AccountID, 10) + "/" + strconv.Itoa(e.PlaceableID)
			if e.Count > 1 {
				a.notify(id,
					locales.NotifyPlaceableTitle(),
					locales.NotifyPlaceableBodyMany(name, placeable, e.Count), e.AccountID)
			} else {
				a.notify(id,
					locales.NotifyPlaceableTitle(),
					locales.NotifyPlaceableBodyOne(name, placeable), e.AccountID)
			}
		case bitcraft.EventCraftDone:
			if !cfg.Notifications.Active {
				continue
			}
			action := actionLabel(bitcraft.ActionCraft)
			if rn := recipeName(st, e.RecipeID); rn != "" {
				action += " · " + rn
			}
			if e.BuildingName != "" {
				action += " · " + e.BuildingName
			}
			a.notify("bc/craft/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.Itoa(e.RecipeID),
				locales.NotifyActiveTitle(),
				locales.NotifyActiveBody(name, action), e.AccountID)
		case bitcraft.EventBuildDone:
			if !cfg.Notifications.Active {
				continue
			}
			action := actionLabel(bitcraft.ActionBuild)
			if e.BuildingName != "" {
				action += " · " + e.BuildingName
			}
			a.notify("bc/build/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.FormatUint(e.Building, 10),
				locales.NotifyActiveTitle(),
				locales.NotifyActiveBody(name, action), e.AccountID)
		case bitcraft.EventTerraformDone:
			if !cfg.Notifications.Active {
				continue
			}
			a.notify("bc/terraform/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.FormatUint(e.Building, 10),
				locales.NotifyActiveTitle(),
				locales.NotifyActiveBody(name, actionLabel(bitcraft.ActionTerraform)), e.AccountID)
		case bitcraft.EventGatherDone:
			if !cfg.Notifications.Active {
				continue
			}
			action := actionLabel(bitcraft.ActionExtract)
			if e.TargetName != "" {
				action += " · " + e.TargetName
			}
			a.notify("bc/gather/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.FormatUint(e.Building, 10),
				locales.NotifyActiveTitle(),
				locales.NotifyActiveBody(name, action), e.AccountID)
		case bitcraft.EventTravelDone:
			if !cfg.Notifications.Travel {
				continue
			}
			a.notify("bc/travel/"+strconv.FormatUint(e.AccountID, 10),
				locales.NotifyTravelTitle(),
				locales.NotifyTravelBody(name), e.AccountID)
		}
	}
}

// staminaNotifyDue reports whether a full-stamina notification passes the
// minimum-use percentage. Zero always notifies.
func staminaNotifyDue(used, max, minUse float64) bool {
	return max <= 0 || used*100 >= minUse*max
}

// healthAlertDue updates the per-account alert state and reports whether this
// health change should notify. It notifies once when HP reaches the configured
// percentage below max and re-arms when HP is full again.
func (a *App) healthAlertDue(e bitcraft.Event, enabled bool, minLoss float64) bool {
	if e.Max <= 0 {
		return false
	}
	a.healthMu.Lock()
	defer a.healthMu.Unlock()
	// Full HP before or after this change ends the current alert episode.
	if e.Value+e.Loss >= e.Max || e.Value >= e.Max {
		delete(a.healthAlerted, e.AccountID)
	}
	if !enabled || e.Loss <= 0 || a.healthAlerted[e.AccountID] {
		return false
	}
	if (e.Max-e.Value)*100 < minLoss*e.Max {
		return false
	}
	a.healthAlerted[e.AccountID] = true
	return true
}

func (a *App) notify(id, title, body string, accountID uint64) {
	n := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: title, Body: body})
	n.OnClick(func() {
		if a.notifyFocus.Peek() && accountID != 0 && a.focusGameWindow(accountID) {
			return
		}
		if a.overlay != nil {
			a.overlay.Show()
		}
	})
	if err := n.Show(); err != nil && !errors.Is(err, mygo.ErrNotificationsDenied) {
		a.log.Warn("notification failed", "err", err)
	} else if err == nil {
		a.log.Info("notification shown", "id", id)
	}
}

// travelNotifyGrace waits after the walk ends before notifying. A new leg can
// start just after the previous one; the wait turns that pause into the same
// trip instead of a false arrival.
const travelNotifyGrace = 2 * time.Second

// notifyTravelDone reports a finished walk when a snapshot goes from moving
// to stopped. The server has no arrival row, so the overlay loop is the only
// place that sees the end of the last leg.
func (a *App) notifyTravelDone(prev, next []bitcraft.AccountView, now time.Time) {
	for _, id := range travelDue(prev, next, now, a.travelPending) {
		a.onEvents([]bitcraft.Event{{Kind: bitcraft.EventTravelDone, AccountID: id}})
	}
}

// travelDue updates the pending arrivals and returns the accounts whose grace
// has passed. An account that walks again or goes offline before then cancels
// its pending notification.
func travelDue(prev, next []bitcraft.AccountView, now time.Time, pending map[uint64]time.Time) []uint64 {
	seen := map[uint64]bool{}
	for _, v := range next {
		seen[v.EntityID] = true
		if v.Travel != nil && v.Travel.Walking || !v.Connected || !v.HasData || !v.Online {
			delete(pending, v.EntityID)
			continue
		}
		for _, p := range prev {
			if p.EntityID != v.EntityID || !travelEnded(p.Travel, now) {
				continue
			}
			if _, ok := pending[v.EntityID]; !ok {
				pending[v.EntityID] = now.Add(travelNotifyGrace)
			}
			break
		}
	}
	var due []uint64
	for id, at := range pending {
		if !seen[id] || now.Before(at) {
			continue
		}
		delete(pending, id)
		due = append(due, id)
	}
	return due
}

// travelEnded reports a real arrival: the last leg's end has passed. Mounting,
// dismounting or cancelling clears the action early and must not notify.
func travelEnded(t *bitcraft.Travel, now time.Time) bool {
	return t != nil && t.Walking && !now.Before(t.EndsAt)
}

func (a *App) testNotification() {
	a.notify("bc/test", locales.AppTitle(), locales.TestNotificationBody(), 0)
}

// focusGameWindow brings the game window belonging to accountID to the
// front, resolving it at click time so a restarted client is never
// confused with a stale handle. False means no window matched.
func (a *App) focusGameWindow(accountID uint64) bool {
	accounts := a.hub.Accounts()
	var acc *bitcraft.Account
	for i := range accounts {
		if accounts[i].EntityID == accountID {
			acc = &accounts[i]
			break
		}
	}
	if acc == nil {
		return false
	}
	// The only-window fallback applies only when this account is the sole
	// tracked account currently online.
	online, accOnline := 0, false
	for _, v := range a.snap.Peek().Accounts {
		if v.Online {
			online++
			if v.EntityID == accountID {
				accOnline = true
			}
		}
	}
	candidates := enumerateGameWindows()
	target, ok := pickGameWindow(*acc, accounts, loadPreviewInstances(), candidates, accOnline && online == 1)
	if !ok {
		a.log.Info("no matching game window for notification click", "account", acc.Username, "candidates", candidates)
		return false
	}
	if activateGameWindow(target) {
		a.log.Info("focused game window", "account", acc.Username, "pid", target.PID, "owner", target.Owner, "sandbox", target.Sandbox)
		return true
	}
	a.log.Warn("game window focus failed", "account", acc.Username, "pid", target.PID, "owner", target.Owner, "sandbox", target.Sandbox)
	return false
}

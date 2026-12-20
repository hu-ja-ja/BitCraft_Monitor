package main

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

// toastLaunch is the toast's launch argument, which Windows hands back to
// the running app's notification activator on a click.
func toastLaunch(accountID uint64) string {
	return "account=" + strconv.FormatUint(accountID, 10)
}

// parseToastLaunch returns the account of a toast's launch argument. The
// settings test uses account 0, which shows the overlay.
func parseToastLaunch(arg string) (uint64, bool) {
	v, ok := strings.CutPrefix(strings.TrimSpace(arg), "account=")
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseUint(v, 10, 64)
	if err != nil {
		return 0, false
	}
	return id, true
}

type notifyKind uint8

const (
	// notifyTest is the settings test notification, which names no account.
	notifyTest notifyKind = iota
	notifyStamina
	notifyHealth
	notifySatiation
	notifyPassive
	notifyPlaceable
	notifyPlaceableGone
	notifyActive
	notifyTravel
	notifyIdle
)

// notifyBadgeDuration is how long a card shows its account's last notification.
const notifyBadgeDuration = 20 * time.Second

// notifyBadgeTick is how often card badges redraw while one is active.
const notifyBadgeTick = 50 * time.Millisecond

type recentNotify struct {
	id    uint64
	kind  notifyKind
	until time.Time
}

// notifyTitle returns kind's title in the app's current language.
func notifyTitle(kind notifyKind) string {
	switch kind {
	case notifyStamina:
		return locales.NotifyStaminaTitle()
	case notifyHealth:
		return locales.NotifyHealthTitle()
	case notifySatiation:
		return locales.NotifySatiationTitle()
	case notifyPassive:
		return locales.NotifyPassiveTitle()
	case notifyPlaceable:
		return locales.NotifyPlaceableTitle()
	case notifyPlaceableGone:
		return locales.NotifyPlaceableGoneTitle()
	case notifyActive:
		return locales.NotifyActiveTitle()
	case notifyTravel:
		return locales.NotifyTravelTitle()
	case notifyIdle:
		return locales.NotifyIdleTitle()
	}
	return locales.AppTitle()
}

// rememberNotify pushes the account's latest notification to the front of
// its card badges and refreshes an existing badge of the same kind.
func (a *App) rememberNotify(accountID uint64, kind notifyKind, now time.Time) {
	if accountID == 0 || kind == notifyTest {
		return
	}
	a.notifyMu.Lock()
	defer a.notifyMu.Unlock()
	if !a.badgeOn[accountID] {
		return
	}
	a.notifySeq++
	next := make([]recentNotify, 0, len(a.recentNotify[accountID])+1)
	next = append(next, recentNotify{
		id:    a.notifySeq,
		kind:  kind,
		until: now.Add(notifyBadgeDuration),
	})
	for _, n := range a.recentNotify[accountID] {
		if n.kind != kind {
			next = append(next, n)
		}
	}
	a.recentNotify[accountID] = next
}

// notifyBadgesFor returns the account's active badges, newest first.
func (a *App) notifyBadgesFor(accountID uint64, now time.Time) []recentNotify {
	a.notifyMu.Lock()
	defer a.notifyMu.Unlock()
	var out []recentNotify
	for _, n := range a.recentNotify[accountID] {
		if n.kind != notifyTest && now.Before(n.until) {
			out = append(out, n)
		}
	}
	return out
}

// hasNotifyBadges reports whether the account has an active badge.
func (a *App) hasNotifyBadges(accountID uint64, now time.Time) bool {
	a.notifyMu.Lock()
	defer a.notifyMu.Unlock()
	for _, n := range a.recentNotify[accountID] {
		if n.kind != notifyTest && now.Before(n.until) {
			return true
		}
	}
	return false
}

// setBadgeAccounts replaces the accounts recording card badges and drops
// stored badges for accounts that no longer record.
func (a *App) setBadgeAccounts(on map[uint64]bool) {
	a.notifyMu.Lock()
	a.badgeOn = on
	for id := range a.recentNotify {
		if !on[id] {
			delete(a.recentNotify, id)
		}
	}
	a.notifyMu.Unlock()
}

// notifyRemaining returns the fraction of a badge's time left.
func notifyRemaining(until, now time.Time) float32 {
	if !now.Before(until) {
		return 0
	}
	f := float32(until.Sub(now)) / float32(notifyBadgeDuration)
	if f > 1 {
		return 1
	}
	return f
}

// badgeTickDue reports whether badges need a redraw now, dropping expired
// entries after asking for the redraw that hides them.
func (a *App) badgeTickDue(now time.Time) bool {
	a.notifyMu.Lock()
	defer a.notifyMu.Unlock()
	due := false
	for accountID, list := range a.recentNotify {
		kept := list[:0]
		for _, n := range list {
			if now.Before(n.until) {
				kept = append(kept, n)
			}
			due = true
		}
		if len(kept) == 0 {
			delete(a.recentNotify, accountID)
		} else {
			a.recentNotify[accountID] = kept
		}
	}
	return due
}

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
		np := cfg.accountNotificationPrefs(e.AccountID)
		switch e.Kind {
		case bitcraft.EventStaminaFull:
			if !np.Stamina || !staminaNotifyDue(e.Used, e.Max, np.StaminaMinUse) {
				continue
			}
			a.notify("bc/stamina/"+strconv.FormatUint(e.AccountID, 10), notifyStamina,
				locales.NotifyStaminaBody(name, fmtNum(e.Value), fmtNum(e.Max)), e.AccountID)
		case bitcraft.EventSatiationChanged:
			if !a.satiationAlertDue(e, np.Satiation, np.SatiationThreshold) {
				continue
			}
			a.notify("bc/satiation/"+strconv.FormatUint(e.AccountID, 10), notifySatiation,
				locales.NotifySatiationBody(name, fmtNum(np.SatiationThreshold), fmtNum(e.Value), fmtNum(e.Max)), e.AccountID)
		case bitcraft.EventHealthChanged:
			if !a.healthAlertDue(e, np.Health, np.HealthMinLoss) {
				continue
			}
			a.notify("bc/health/"+strconv.FormatUint(e.AccountID, 10), notifyHealth,
				locales.NotifyHealthBody(name, fmtNum(e.Max-e.Value), fmtNum(e.Value), fmtNum(e.Max)), e.AccountID)
		case bitcraft.EventPassiveDone:
			if !np.Passive {
				continue
			}
			building := e.BuildingName
			if building == "" {
				building = locales.StationFallback()
			}
			recipe := recipeName(st, e.RecipeID)
			id := "bc/passive/" + strconv.FormatUint(e.AccountID, 10) + "/" + strconv.Itoa(e.RecipeID)
			if e.Count > 1 {
				a.notify(id, notifyPassive,
					locales.NotifyPassiveBodyMany(name, building, recipe, e.Count), e.AccountID)
			} else {
				a.notify(id, notifyPassive,
					locales.NotifyPassiveBodyOne(name, building, recipe), e.AccountID)
			}
		case bitcraft.EventPlaceableGrown:
			if !np.Placeable {
				continue
			}
			kind, body := placeableNotice(st, e, name)
			id := "bc/placeable/" + strconv.FormatUint(e.AccountID, 10) + "/" + strconv.Itoa(e.PlaceableID)
			a.notify(id, kind, body, e.AccountID)
		case bitcraft.EventCraftDone:
			if !np.Active {
				continue
			}
			action := actionLabel(bitcraft.ActionCraft)
			if rn := recipeName(st, e.RecipeID); rn != "" {
				action += " · " + rn
			}
			if e.BuildingName != "" {
				action += " · " + e.BuildingName
			}
			a.notify("bc/craft/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.Itoa(e.RecipeID), notifyActive,
				locales.NotifyActiveBody(name, action), e.AccountID)
		case bitcraft.EventBuildDone:
			if !np.Active {
				continue
			}
			action := actionLabel(bitcraft.ActionBuild)
			if e.BuildingName != "" {
				action += " · " + e.BuildingName
			}
			a.notify("bc/build/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.FormatUint(e.Building, 10), notifyActive,
				locales.NotifyActiveBody(name, action), e.AccountID)
		case bitcraft.EventTerraformDone:
			if !np.Active {
				continue
			}
			a.notify("bc/terraform/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.FormatUint(e.Building, 10), notifyActive,
				locales.NotifyActiveBody(name, actionLabel(bitcraft.ActionTerraform)), e.AccountID)
		case bitcraft.EventGatherDone:
			if !np.Active {
				continue
			}
			action := actionLabel(bitcraft.ActionExtract)
			if e.TargetName != "" {
				action += " · " + e.TargetName
			}
			a.notify("bc/gather/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.FormatUint(e.Building, 10), notifyActive,
				locales.NotifyActiveBody(name, action), e.AccountID)
		case bitcraft.EventTravelDone:
			if !np.Travel {
				continue
			}
			a.notify("bc/travel/"+strconv.FormatUint(e.AccountID, 10), notifyTravel,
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

// satiationAlertDue updates the per-account low-satiation state and reports
// whether this change should notify. It notifies once when satiation drops
// below the configured percentage and re-arms at or above it. Zero disables.
func (a *App) satiationAlertDue(e bitcraft.Event, enabled bool, threshold float64) bool {
	if e.Max <= 0 {
		return false
	}
	a.satiationMu.Lock()
	defer a.satiationMu.Unlock()
	if threshold <= 0 || e.Value*100 >= threshold*e.Max {
		delete(a.satiationAlerted, e.AccountID)
		return false
	}
	if !enabled || a.satiationAlerted[e.AccountID] {
		return false
	}
	a.satiationAlerted[e.AccountID] = true
	return true
}

func (a *App) notify(id string, kind notifyKind, body string, accountID uint64) {
	if accountID != 0 {
		a.rememberNotify(accountID, kind, time.Now())
	}
	a.showSystemNotification(id, notifyTitle(kind), body, accountID)
}

// notificationClicked applies the configured click action: focus the
// account's game window when enabled and found, else show the overlay.
func (a *App) notificationClicked(accountID uint64) {
	mygo.RunOnMain(func() {
		a.log.Info("notification clicked", "account", accountID)
		if a.notifyFocus.Peek() && accountID != 0 && a.focusGameWindow(accountID) {
			return
		}
		if a.overlay != nil {
			a.overlay.Show()
		}
	})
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

// notifyIdleAccounts reports accounts that have stood idle for their configured
// threshold. The overlay loop is the only place that sees time pass without a
// relay update, so idle detection runs here.
func (a *App) notifyIdleAccounts(views []bitcraft.AccountView, now time.Time) {
	if a.idleAlerted == nil {
		a.idleAlerted = map[uint64]time.Time{}
	}
	cfg := a.cfg.Get()
	due := idleDue(views, now, a.idleAlerted, func(id uint64) (bool, int) {
		np := cfg.accountNotificationPrefs(id)
		return np.Idle, np.IdleSeconds
	})
	if len(due) == 0 {
		return
	}
	names := map[uint64]string{}
	for _, v := range views {
		names[v.EntityID] = v.Username
	}
	for _, id := range due {
		name := names[id]
		if name == "" {
			name = strconv.FormatUint(id, 10)
		}
		seconds := cfg.accountNotificationPrefs(id).IdleSeconds
		a.notify("bc/idle/"+strconv.FormatUint(id, 10), notifyIdle,
			locales.NotifyIdleBody(name, seconds), id)
	}
}

// idleDue updates the per-account idle alert state and returns the accounts
// whose idle time just reached their enabled threshold. It records which
// idle spell (its IdleSince) was notified: a new spell re-arms, while a
// temporary disconnect keeps the record so reconnecting does not repeat it.
func idleDue(views []bitcraft.AccountView, now time.Time, alerted map[uint64]time.Time, prefs func(uint64) (bool, int)) []uint64 {
	var due []uint64
	idle := map[uint64]bool{}
	for _, v := range views {
		if !v.HasData || !v.Online || v.IdleSince.IsZero() {
			delete(alerted, v.EntityID)
			continue
		}
		idle[v.EntityID] = true
		if at, ok := alerted[v.EntityID]; ok && !at.Equal(v.IdleSince) {
			delete(alerted, v.EntityID)
		}
		enabled, seconds := prefs(v.EntityID)
		if !enabled || seconds <= 0 {
			delete(alerted, v.EntityID)
			continue
		}
		if !v.Connected {
			continue
		}
		if _, ok := alerted[v.EntityID]; ok {
			continue
		}
		if now.Sub(v.IdleSince) < time.Duration(seconds)*time.Second {
			continue
		}
		alerted[v.EntityID] = v.IdleSince
		due = append(due, v.EntityID)
	}
	for id := range alerted {
		if !idle[id] {
			delete(alerted, id)
		}
	}
	return due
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
	a.notify("bc/test", notifyTest, locales.TestNotificationBody(), 0)
}

// placeableNotice returns the notification kind and body for a grown
// placeable: ones that only disappear are worded as expired, others as grown.
func placeableNotice(st *bitcraft.Static, e bitcraft.Event, name string) (notifyKind, string) {
	placeable := placeableName(st, e.PlaceableID)
	if st.PlaceableExpires(e.PlaceableID) {
		if e.Count > 1 {
			return notifyPlaceableGone, locales.NotifyPlaceableGoneBodyMany(name, placeable, e.Count)
		}
		return notifyPlaceableGone, locales.NotifyPlaceableGoneBodyOne(name, placeable)
	}
	if e.Count > 1 {
		return notifyPlaceable, locales.NotifyPlaceableBodyMany(name, placeable, e.Count)
	}
	return notifyPlaceable, locales.NotifyPlaceableBodyOne(name, placeable)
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

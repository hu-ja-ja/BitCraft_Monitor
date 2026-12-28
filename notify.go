package main

import (
	"math"
	"slices"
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
	notifyTameableCare
	notifyActive
	notifyTravel
	notifyIdle
	notifySpawn
	notifyBuff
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

// notice is the data behind one notification. It stays structured so the
// history can render the same event in whatever language is current.
type notice struct {
	account     string
	action      int
	recipeID    int
	placeableID int
	// placeableUnknown remembers that the expiry data was not loaded when
	// the placeable event fired, so the history can reword it once it is.
	placeableUnknown bool
	buildingDesc     int
	resourceID       int
	value            float64
	max              float64
	threshold        float64
	count            int
	seconds          int
	building         string
	target           string
	spawn            bitcraft.SpawnRef
	buffIDs          []int
	buffNames        []string
}

// notifyRecord is one entry of the session's notification history.
type notifyRecord struct {
	id        uint64
	at        time.Time
	accountID uint64
	kind      notifyKind
	notice
}

// notifyHistoryLimit bounds the in-memory history. Oldest entries go first.
const notifyHistoryLimit = 500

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
	case notifyTameableCare:
		return locales.NotifyTameableCareTitle()
	case notifyActive:
		return locales.NotifyActiveTitle()
	case notifyTravel:
		return locales.NotifyTravelTitle()
	case notifyIdle:
		return locales.NotifyIdleTitle()
	case notifySpawn:
		return locales.NotifySpawnTitle()
	case notifyBuff:
		return locales.NotifyBuffTitle()
	}
	return locales.AppTitle()
}

// body renders n's notification text in the current language. Names that
// follow the game data language are resolved now, so a language change
// updates existing history entries too.
func (n notice) body(kind notifyKind, st *bitcraft.Static) string {
	switch kind {
	case notifyStamina:
		return locales.NotifyStaminaBody(n.account, fmtNum(n.value), fmtNum(n.max))
	case notifyHealth:
		return locales.NotifyHealthBody(n.account, fmtNum(n.max-n.value), fmtNum(n.value), fmtNum(n.max))
	case notifySatiation:
		return locales.NotifySatiationBody(n.account, fmtNum(n.threshold), fmtNum(n.value), fmtNum(n.max))
	case notifyPassive:
		building := n.buildingText(st)
		if building == "" {
			building = locales.StationFallback()
		}
		recipe := recipeName(st, n.recipeID)
		if n.count > 1 {
			return locales.NotifyPassiveBodyMany(n.account, building, recipe, n.count)
		}
		return locales.NotifyPassiveBodyOne(n.account, building, recipe)
	case notifyPlaceable, notifyPlaceableGone:
		placeable := placeableName(st, n.placeableID)
		gone := kind == notifyPlaceableGone
		if n.placeableUnknown && st != nil {
			if grows, ok := st.PlaceableGrowth[n.placeableID]; ok {
				gone = !grows
			}
		}
		switch {
		case gone && n.count > 1:
			return locales.NotifyPlaceableGoneBodyMany(n.account, placeable, n.count)
		case gone:
			return locales.NotifyPlaceableGoneBodyOne(n.account, placeable)
		case n.count > 1:
			return locales.NotifyPlaceableBodyMany(n.account, placeable, n.count)
		default:
			return locales.NotifyPlaceableBodyOne(n.account, placeable)
		}
	case notifyTameableCare:
		placeable := placeableName(st, n.placeableID)
		if n.count > 1 {
			return locales.NotifyTameableCareBodyMany(n.account, placeable, n.count)
		}
		return locales.NotifyTameableCareBodyOne(n.account, placeable)
	case notifyActive:
		return locales.NotifyActiveBody(n.account, n.actionText(st))
	case notifyTravel:
		return locales.NotifyTravelBody(n.account)
	case notifyIdle:
		return locales.NotifyIdleBody(n.account, n.seconds)
	case notifySpawn:
		return locales.NotifySpawnBody(n.account, spawnName(st, n.spawn))
	case notifyBuff:
		return locales.NotifyBuffBody(n.account, n.buffText(st))
	}
	return ""
}

// buffText renders the ended buffs in the current game data language,
// falling back to the names captured when the notification fired.
func (n notice) buffText(st *bitcraft.Static) string {
	names := make([]string, len(n.buffIDs))
	for i, id := range n.buffIDs {
		var name string
		if st != nil {
			if b, ok := st.Buff(id); ok {
				name = b.Name
			}
		}
		if name == "" && i < len(n.buffNames) {
			name = n.buffNames[i]
		}
		names[i] = name
	}
	return strings.Join(names, ", ")
}

// spawnName resolves a spawn's display name from the current game data,
// falling back to its group name while the data is still loading.
func spawnName(st *bitcraft.Static, ref bitcraft.SpawnRef) string {
	var name string
	if st != nil {
		switch ref.Type {
		case bitcraft.SpawnPlaceable:
			name = st.PlaceableName(ref.ID)
		case bitcraft.SpawnResource:
			name = st.Resources[ref.ID].Name
		case bitcraft.SpawnBuilding:
			name = st.BuildingName(ref.ID)
		}
	}
	if name != "" {
		return name
	}
	if st != nil {
		if group := st.SpawnGroupName(ref.Group); group != "" {
			return group
		}
	}
	return locales.NotifySpawnsSection()
}

// logParts splits the rendered text into the account name and the rest of
// the message, so the history can set the name apart. Current catalogs all
// start with "{name}: "; without that prefix the whole text stays the message.
func (n notice) logParts(kind notifyKind, st *bitcraft.Static) (name, message string) {
	text := n.body(kind, st)
	if n.account != "" {
		if rest, ok := strings.CutPrefix(text, n.account+": "); ok {
			return n.account, rest
		}
	}
	return "", text
}

// buildingText resolves the building description in the current game data,
// keeping the stored name as a fallback while the data is loading.
func (n notice) buildingText(st *bitcraft.Static) string {
	if n.buildingDesc != 0 && st != nil {
		if name := st.BuildingName(n.buildingDesc); name != "" {
			return name
		}
	}
	return n.building
}

// constructionText resolves a built building or construction recipe name.
func (n notice) constructionText(st *bitcraft.Static) string {
	if n.recipeID != 0 && st != nil {
		if name := st.ConstructionName(n.recipeID); name != "" {
			return name
		}
	}
	return n.building
}

// resourceText resolves a gathering target's resource name.
func (n notice) resourceText(st *bitcraft.Static) string {
	if n.resourceID != 0 && st != nil {
		if res, ok := st.Resource(n.resourceID); ok && res.Name != "" {
			return res.Name
		}
	}
	return n.target
}

// actionText names the finished action with the game names that went with it.
func (n notice) actionText(st *bitcraft.Static) string {
	action := actionLabel(n.action)
	switch n.action {
	case bitcraft.ActionCraft:
		action += " · " + recipeName(st, n.recipeID)
		if building := n.buildingText(st); building != "" {
			action += " · " + building
		}
	case bitcraft.ActionBuild:
		if building := n.constructionText(st); building != "" {
			action += " · " + building
		}
	case bitcraft.ActionExtract:
		if target := n.resourceText(st); target != "" {
			action += " · " + target
		}
	default:
		if n.recipeID != 0 {
			action += " · " + recipeName(st, n.recipeID)
		}
		if building := n.buildingText(st); building != "" {
			action += " · " + building
		}
		if target := n.resourceText(st); target != "" {
			action += " · " + target
		}
	}
	return action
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
	list := a.recentNotify[accountID]
	all := len(list) > 0
	for _, n := range list {
		if n.kind == notifyTest || !now.Before(n.until) {
			all = false
			break
		}
	}
	if all {
		// Published badge slices are replaced, never edited in place.
		return list
	}
	var out []recentNotify
	for _, n := range list {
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
		if len(list) == 0 {
			delete(a.recentNotify, accountID)
			continue
		}
		due = true
		changed := false
		for _, n := range list {
			if !now.Before(n.until) {
				changed = true
				break
			}
		}
		if !changed {
			continue
		}
		kept := make([]recentNotify, 0, len(list))
		for _, n := range list {
			if now.Before(n.until) {
				kept = append(kept, n)
			}
		}
		if len(kept) == 0 {
			delete(a.recentNotify, accountID)
		} else {
			a.recentNotify[accountID] = kept
		}
	}
	return due
}

const (
	deferredSpawnTTL   = 2 * time.Minute
	deferredSpawnLimit = 64
)

type deferredSpawn struct {
	event bitcraft.Event
	at    time.Time
}

func (a *App) onEvents(events []bitcraft.Event) {
	a.dispatchEvents(events, a.staticData(), time.Now())
}

func (a *App) dispatchEvents(events []bitcraft.Event, st *bitcraft.Static, now time.Time) {
	cfg := a.cfg.Get()
	accountName := func(id uint64) string {
		for _, acc := range cfg.Accounts {
			if acc.EntityID == id && acc.Username != "" {
				return acc.Username
			}
		}
		return strconv.FormatUint(id, 10)
	}
	for _, e := range events {
		name := accountName(e.AccountID)
		np := cfg.accountNotificationPrefs(e.AccountID)
		switch e.Kind {
		case bitcraft.EventStaminaFull:
			if !np.Stamina || !staminaNotifyDue(e.Used, e.Max, np.StaminaMinUse) {
				continue
			}
			a.notify("bc/stamina/"+strconv.FormatUint(e.AccountID, 10), notifyStamina,
				notice{account: name, value: e.Value, max: e.Max}, e.AccountID)
		case bitcraft.EventSatiationChanged:
			if !a.satiationAlertDue(e, np.Satiation, np.SatiationThreshold) {
				continue
			}
			a.notify("bc/satiation/"+strconv.FormatUint(e.AccountID, 10), notifySatiation,
				notice{account: name, threshold: np.SatiationThreshold, value: e.Value, max: e.Max}, e.AccountID)
		case bitcraft.EventHealthChanged:
			if !a.healthAlertDue(e, np.Health, np.HealthMinLoss) {
				continue
			}
			a.notify("bc/health/"+strconv.FormatUint(e.AccountID, 10), notifyHealth,
				notice{account: name, value: e.Value, max: e.Max}, e.AccountID)
		case bitcraft.EventPassiveDone:
			if !np.Passive {
				continue
			}
			id := "bc/passive/" + strconv.FormatUint(e.AccountID, 10) + "/" + strconv.Itoa(e.RecipeID)
			a.notify(id, notifyPassive,
				notice{account: name, building: e.BuildingName, buildingDesc: e.BuildingDescriptionID,
					recipeID: e.RecipeID, count: e.Count}, e.AccountID)
		case bitcraft.EventPlaceableGrown:
			if !np.Placeable {
				continue
			}
			if st == nil {
				a.deferPlaceable(e, now)
				continue
			}
			silenced := cfg.Notifications.SilencedPlaceables
			switch placeableEventRouteFor(np, silenced, st, e.PlaceableID) {
			case placeableRouteCare:
				a.notify("bc/placeable/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.Itoa(e.PlaceableID),
					notifyTameableCare,
					notice{account: name, placeableID: e.PlaceableID, count: e.Count}, e.AccountID)
			case placeableRouteNormal:
				kind, notice := placeableNotice(st, e, name)
				id := "bc/placeable/" + strconv.FormatUint(e.AccountID, 10) + "/" + strconv.Itoa(e.PlaceableID)
				a.notify(id, kind, notice, e.AccountID)
			}
		case bitcraft.EventCraftDone:
			if !np.Active {
				continue
			}
			a.notify("bc/craft/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.Itoa(e.RecipeID), notifyActive,
				notice{account: name, action: bitcraft.ActionCraft, recipeID: e.RecipeID,
					building: e.BuildingName, buildingDesc: e.BuildingDescriptionID}, e.AccountID)
		case bitcraft.EventBuildDone:
			if !np.Active {
				continue
			}
			a.notify("bc/build/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.FormatUint(e.Building, 10), notifyActive,
				notice{account: name, action: bitcraft.ActionBuild, recipeID: e.RecipeID, building: e.BuildingName}, e.AccountID)
		case bitcraft.EventTerraformDone:
			if !np.Active {
				continue
			}
			a.notify("bc/terraform/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.FormatUint(e.Building, 10), notifyActive,
				notice{account: name, action: bitcraft.ActionTerraform}, e.AccountID)
		case bitcraft.EventGatherDone:
			if !np.Active {
				continue
			}
			a.notify("bc/gather/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.FormatUint(e.Building, 10), notifyActive,
				notice{account: name, action: bitcraft.ActionExtract, resourceID: e.ResourceID, target: e.TargetName}, e.AccountID)
		case bitcraft.EventTravelDone:
			if !np.Travel {
				continue
			}
			a.notify("bc/travel/"+strconv.FormatUint(e.AccountID, 10), notifyTravel,
				notice{account: name}, e.AccountID)
		case bitcraft.EventSpawn:
			ref := e.Spawn
			if ref.Type == bitcraft.SpawnPlaceable {
				if !st.SpawnDataReady() {
					a.deferSpawn(e, now)
					continue
				}
				resolved, ok := st.PersonalSpawnRef(ref.ID)
				if !ok {
					continue
				}
				ref = resolved
			}
			if !spawnAlertEnabled(np, cfg.Notifications.SilencedSpawns, ref) {
				continue
			}
			a.notify("bc/spawn/"+strconv.FormatUint(e.AccountID, 10)+"/"+strconv.FormatUint(e.EntityID, 10),
				notifySpawn, notice{account: name, spawn: ref}, e.AccountID)
		}
	}
}

// deferSpawn keeps a personal placeable spawn until the static spawn
// metadata loads, so the first launch does not miss it. The queue is bounded
// and old entries are dropped when the game data never arrives.
func (a *App) deferSpawn(e bitcraft.Event, at time.Time) {
	a.deferredMu.Lock()
	defer a.deferredMu.Unlock()
	if len(a.deferredSpawns) >= deferredSpawnLimit {
		a.deferredSpawns = a.deferredSpawns[1:]
	}
	a.deferredSpawns = append(a.deferredSpawns, deferredSpawn{event: e, at: at})
}

// deferPlaceable keeps a placeable notification until static data loads, so
// its outcome and filter can be resolved.
func (a *App) deferPlaceable(e bitcraft.Event, at time.Time) {
	a.deferredMu.Lock()
	defer a.deferredMu.Unlock()
	if len(a.deferredPlaceables) >= deferredSpawnLimit {
		a.deferredPlaceables = a.deferredPlaceables[1:]
	}
	a.deferredPlaceables = append(a.deferredPlaceables, deferredSpawn{event: e, at: at})
}

// flushDeferredSpawns runs on the main thread after the static data view is
// refreshed, and dispatches queued spawns and placeable events once their
// metadata is available.
func (a *App) flushDeferredSpawns() {
	a.deferredMu.Lock()
	if len(a.deferredSpawns) == 0 && len(a.deferredPlaceables) == 0 {
		a.deferredMu.Unlock()
		return
	}
	a.deferredMu.Unlock()
	now := time.Now()
	st := a.staticData()
	spawnReady := st.SpawnDataReady()
	placeableReady := st != nil
	a.deferredMu.Lock()
	keep := func(list []deferredSpawn, ready bool) (pending, run []deferredSpawn) {
		for _, d := range list {
			if now.Sub(d.at) > deferredSpawnTTL {
				continue
			}
			if !ready {
				pending = append(pending, d)
				continue
			}
			run = append(run, d)
		}
		return pending, run
	}
	pendingSpawns, runSpawns := keep(a.deferredSpawns, spawnReady)
	pendingPlaceables, runPlaceables := keep(a.deferredPlaceables, placeableReady)
	a.deferredSpawns = pendingSpawns
	a.deferredPlaceables = pendingPlaceables
	a.deferredMu.Unlock()
	run := append(runSpawns, runPlaceables...)
	if len(run) == 0 {
		return
	}
	events := make([]bitcraft.Event, len(run))
	for i, d := range run {
		events[i] = d.event
	}
	a.dispatchEvents(events, st, now)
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

// toastSink sends a notification and is replaced in tests to avoid OS toasts.
var toastSink = func(a *App, id, title, body string, accountID uint64) {
	a.showSystemNotification(id, title, body, accountID)
}

func (a *App) notify(id string, kind notifyKind, n notice, accountID uint64) {
	a.notifyAt(id, kind, n, accountID, time.Now(), true)
}

// notifyAt shows a notification unless the same id notified within the
// configured cooldown. Suppressed notifications skip badges and history too.
// record is false for snooze reminders, which show only the toast.
func (a *App) notifyAt(id string, kind notifyKind, n notice, accountID uint64, now time.Time, record bool) {
	cooldown := time.Duration(a.cfg.Get().Notifications.NotifyCooldownSeconds) * time.Second
	if !a.allowNotify(id, now, cooldown) {
		return
	}
	if record {
		if accountID != 0 {
			a.rememberNotify(accountID, kind, now)
		}
		a.rememberHistory(kind, n, accountID, now)
	}
	title := notifyTitle(kind)
	body := n.body(kind, a.staticData())
	toastSink(a, id, title, body, accountID)
}

// allowNotify reports whether id may notify now, recording the time when it
// does. A zero cooldown disables suppression but still records the time.
func (a *App) allowNotify(id string, now time.Time, cooldown time.Duration) bool {
	a.notifyMu.Lock()
	defer a.notifyMu.Unlock()
	if a.notifyLast == nil {
		a.notifyLast = map[string]time.Time{}
	}
	if cooldown > 0 {
		if last, ok := a.notifyLast[id]; ok && now.Sub(last) < cooldown {
			return false
		}
	}
	a.notifyLast[id] = now
	if len(a.notifyLast) > notifyLastPruneAt {
		for key, at := range a.notifyLast {
			if now.Sub(at) > notifyLastTTL {
				delete(a.notifyLast, key)
			}
		}
	}
	return true
}

const (
	notifyLastPruneAt = 512
	notifyLastTTL     = 24 * time.Hour
)

// staticData returns the current game data, or nil while it is loading.
func (a *App) staticData() *bitcraft.Static {
	if a.hub == nil {
		return nil
	}
	return a.hub.Static()
}

// rememberHistory queues a record for the main thread, where the history
// signal is owned. The time is the moment the notification fired.
func (a *App) rememberHistory(kind notifyKind, n notice, accountID uint64, at time.Time) {
	if a.notifyHistory == nil {
		return
	}
	mygo.RunOnMain(func() {
		a.appendHistoryRecord(kind, n, accountID, at)
	})
}

// appendHistoryRecord adds one entry on the main thread. Test notifications
// never enter the history.
func (a *App) appendHistoryRecord(kind notifyKind, n notice, accountID uint64, at time.Time) {
	if kind == notifyTest || a.notifyHistory == nil {
		return
	}
	a.notifyHistorySeq++
	rec := notifyRecord{
		id:        a.notifyHistorySeq,
		at:        at,
		accountID: accountID,
		kind:      kind,
		notice:    n,
	}
	a.notifyHistory.Set(appendNotifyRecord(a.notifyHistory.Peek(), rec, notifyHistoryLimit))
}

// appendNotifyRecord puts rec in front of list and keeps at most limit items.
func appendNotifyRecord(list []notifyRecord, rec notifyRecord, limit int) []notifyRecord {
	if limit <= 0 {
		return nil
	}
	out := make([]notifyRecord, 0, min(len(list)+1, limit))
	out = append(out, rec)
	out = append(out, list[:min(len(list), limit-1)]...)
	return out
}

// notificationClicked applies the configured click action: focus the
// account's game window when enabled and found, else show the overlay.
func (a *App) notificationClicked(accountID uint64) {
	mygo.RunOnMain(func() {
		a.log.Info("notification clicked", "account", accountID)
		if a.notifyFocus.Peek() && accountID != 0 && a.focusGame(accountID) {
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
	if len(a.travelPending) == 0 && !hasAnyTravel(prev) && !hasAnyTravel(next) {
		return
	}
	cfg := a.cfg.Get()
	for _, id := range travelDue(prev, next, now, a.travelPending, func(id uint64) int {
		return cfg.accountNotificationPrefs(id).TravelMinDistance
	}) {
		a.onEvents([]bitcraft.Event{{Kind: bitcraft.EventTravelDone, AccountID: id}})
	}
}

func hasAnyTravel(views []bitcraft.AccountView) bool {
	for _, v := range views {
		if v.Travel != nil {
			return true
		}
	}
	return false
}

const (
	idleSnoozeInterval = 30 * time.Second
	idleSnoozeLimit    = 10
)

type idleAlert struct {
	since   time.Time
	next    time.Time
	repeats int
}

type idlePrefs struct {
	Enabled bool
	Seconds int
	Snooze  bool
}

type idleNotification struct {
	AccountID uint64
	Repeat    bool
}

// notifyIdleAccounts reports accounts that have stood idle for their configured
// threshold. The overlay loop is the only place that sees time pass without a
// relay update, so idle detection runs here.
func (a *App) notifyIdleAccounts(views []bitcraft.AccountView, now time.Time) {
	if a.idleAlerted == nil {
		a.idleAlerted = map[uint64]idleAlert{}
	}
	if len(a.idleAlerted) == 0 {
		anyIdle := false
		for _, v := range views {
			if !v.IdleSince.IsZero() {
				anyIdle = true
				break
			}
		}
		if !anyIdle {
			return
		}
	}
	cfg := a.cfg.Get()
	due := idleDue(views, now, a.idleAlerted, func(id uint64) idlePrefs {
		np := cfg.accountNotificationPrefs(id)
		return idlePrefs{Enabled: np.Idle, Seconds: np.IdleSeconds, Snooze: np.IdleSnooze}
	})
	if len(due) == 0 {
		return
	}
	names := map[uint64]string{}
	for _, v := range views {
		names[v.EntityID] = v.Username
	}
	for _, d := range due {
		id := d.AccountID
		name := names[id]
		if name == "" {
			name = strconv.FormatUint(id, 10)
		}
		seconds := cfg.accountNotificationPrefs(id).IdleSeconds
		n := notice{account: name, seconds: seconds}
		key := "bc/idle/" + strconv.FormatUint(id, 10)
		a.notifyAt(key, notifyIdle, n, id, time.Now(), !d.Repeat)
	}
}

// idleDue updates the per-account idle alert state and returns the accounts
// due for a notification: the first after the threshold, then snooze repeats
// while the same idle spell continues. A new idle spell re-arms, while a
// temporary disconnect keeps the state so reconnecting does not restart it.
func idleDue(views []bitcraft.AccountView, now time.Time, alerts map[uint64]idleAlert, prefs func(uint64) idlePrefs) []idleNotification {
	var due []idleNotification
	for _, v := range views {
		if !v.HasData || !v.Online || v.IdleSince.IsZero() {
			delete(alerts, v.EntityID)
			continue
		}
		p := prefs(v.EntityID)
		if !p.Enabled || p.Seconds <= 0 {
			delete(alerts, v.EntityID)
			continue
		}
		alert, ok := alerts[v.EntityID]
		if ok && !alert.since.Equal(v.IdleSince) {
			delete(alerts, v.EntityID)
			ok = false
		}
		if !v.Connected {
			continue
		}
		if !ok {
			if now.Sub(v.IdleSince) < time.Duration(p.Seconds)*time.Second {
				continue
			}
			alert = idleAlert{since: v.IdleSince}
			if p.Snooze {
				alert.next = now.Add(idleSnoozeInterval)
			}
			alerts[v.EntityID] = alert
			due = append(due, idleNotification{AccountID: v.EntityID})
			continue
		}
		if !p.Snooze {
			if !alert.next.IsZero() {
				alert.next = time.Time{}
				alerts[v.EntityID] = alert
			}
			continue
		}
		if alert.next.IsZero() {
			if alert.repeats >= idleSnoozeLimit {
				continue
			}
			alert.next = now.Add(idleSnoozeInterval)
			alerts[v.EntityID] = alert
			continue
		}
		if now.Before(alert.next) {
			continue
		}
		if alert.repeats >= idleSnoozeLimit {
			alert.next = time.Time{}
			alerts[v.EntityID] = alert
			continue
		}
		alert.repeats++
		if alert.repeats < idleSnoozeLimit {
			alert.next = now.Add(idleSnoozeInterval)
		} else {
			alert.next = time.Time{}
		}
		alerts[v.EntityID] = alert
		due = append(due, idleNotification{AccountID: v.EntityID, Repeat: true})
	}
	for id := range alerts {
		if _, ok := accountViewByID(views, id); !ok {
			delete(alerts, id)
		}
	}
	return due
}

func accountViewByID(views []bitcraft.AccountView, id uint64) (bitcraft.AccountView, bool) {
	for _, v := range views {
		if v.EntityID == id {
			return v, true
		}
	}
	return bitcraft.AccountView{}, false
}

type travelPoint struct {
	x, z float64
	dim  int
	ok   bool
}

type travelTrack struct {
	at       time.Time
	from, to travelPoint
}

func viewTravelPoint(v bitcraft.AccountView) travelPoint {
	if v.Position == nil {
		return travelPoint{}
	}
	return travelPoint{x: v.Position.X, z: v.Position.Z, dim: v.Position.Dimension, ok: true}
}

// travelDistance returns the hex-grid distance in small hex tiles between two
// positions, or false when they cannot be compared.
func travelDistance(a, b travelPoint) (float64, bool) {
	if !a.ok || !b.ok || a.dim != b.dim {
		return 0, false
	}
	ax, az := a.x-a.z/2, a.z
	bx, bz := b.x-b.z/2, b.z
	ay, by := -ax-az, -bx-bz
	return (math.Abs(bx-ax) + math.Abs(by-ay) + math.Abs(bz-az)) / 2, true
}

// travelDue updates the pending arrivals and returns the accounts whose grace
// has passed and whose trip reached the minimum distance. An account that
// walks again or goes offline before then cancels its pending notification.
func travelDue(prev, next []bitcraft.AccountView, now time.Time, pending map[uint64]travelTrack, minDistance func(uint64) int) []uint64 {
	for _, v := range next {
		if !v.Connected || !v.HasData || !v.Online {
			delete(pending, v.EntityID)
			continue
		}
		p, hasPrev := accountViewByID(prev, v.EntityID)
		if v.Travel != nil && v.Travel.Walking {
			t, ok := pending[v.EntityID]
			if !ok {
				from := travelPoint{}
				if hasPrev && (p.Travel == nil || !p.Travel.Walking) {
					from = viewTravelPoint(p)
				}
				t = travelTrack{from: from}
			}
			t.at = time.Time{}
			pending[v.EntityID] = t
			continue
		}
		t, ok := pending[v.EntityID]
		if hasPrev && travelEnded(p.Travel, now) {
			if !ok {
				t = travelTrack{}
			}
			if t.at.IsZero() {
				t.at = now.Add(travelNotifyGrace)
				t.to = viewTravelPoint(v)
			}
			pending[v.EntityID] = t
			continue
		}
		if ok && t.at.IsZero() {
			delete(pending, v.EntityID)
		}
	}
	for id := range pending {
		if _, ok := accountViewByID(next, id); !ok {
			delete(pending, id)
		}
	}
	var due []uint64
	for id, t := range pending {
		if t.at.IsZero() || now.Before(t.at) {
			continue
		}
		delete(pending, id)
		if d, ok := travelDistance(t.from, t.to); ok && d < float64(minDistance(id)) {
			continue
		}
		due = append(due, id)
	}
	return due
}

// travelEnded reports a real arrival: the last leg's end has passed. Mounting,
// dismounting or cancelling clears the action early and must not notify.
func travelEnded(t *bitcraft.Travel, now time.Time) bool {
	return t != nil && t.Walking && !now.Before(t.EndsAt)
}

type endedBuffs struct {
	AccountID uint64
	Username  string
	Buffs     []bitcraft.ActiveBuff
}

// buffsEnded returns the buffs that vanished while an account stayed online
// and connected. A missing previous observation, an offline or disconnected
// account, and buffs that only look gone because the game data is reloading
// must not notify.
func buffsEnded(prev, next []bitcraft.AccountView) []endedBuffs {
	hasBuffs := false
	for _, v := range prev {
		if len(v.Buffs) > 0 {
			hasBuffs = true
			break
		}
	}
	if !hasBuffs {
		return nil
	}
	var out []endedBuffs
	for _, v := range next {
		if !v.Connected || !v.HasData || !v.Online {
			continue
		}
		p, ok := accountViewByID(prev, v.EntityID)
		if !ok || !p.Connected || !p.HasData || !p.Online {
			continue
		}
		var gone []bitcraft.ActiveBuff
		for _, b := range p.Buffs {
			if hasBuff(v.Buffs, b.ID) || hasBuff(gone, b.ID) {
				continue
			}
			gone = append(gone, b)
		}
		if len(gone) > 0 {
			out = append(out, endedBuffs{AccountID: v.EntityID, Username: v.Username, Buffs: gone})
		}
	}
	return out
}

func hasBuff(buffs []bitcraft.ActiveBuff, id int) bool {
	for _, b := range buffs {
		if b.ID == id {
			return true
		}
	}
	return false
}

type endedBuffNotice struct {
	AccountID uint64
	Username  string
	IDs       []int
	Names     []string
}

// buffEndNotices picks the ended buffs that pass the notification switch and
// shared filter between two overlay snapshots.
func buffEndNotices(cfg Config, prev, next bitcraft.Snapshot) []endedBuffNotice {
	if prev.Static != int(bitcraft.StaticReady) || next.Static != int(bitcraft.StaticReady) {
		return nil
	}
	var out []endedBuffNotice
	for _, e := range buffsEnded(prev.Accounts, next.Accounts) {
		np := cfg.accountNotificationPrefs(e.AccountID)
		var ids []int
		var names []string
		for _, b := range e.Buffs {
			ref := bitcraft.BuffRef{ID: b.ID, Family: b.Family, Category: b.Category}
			if buffAlertEnabled(np, cfg.Notifications.SilencedBuffs, ref) {
				ids = append(ids, b.ID)
				names = append(names, b.Name)
			}
		}
		if len(ids) == 0 {
			continue
		}
		out = append(out, endedBuffNotice{AccountID: e.AccountID, Username: e.Username, IDs: ids, Names: names})
	}
	return out
}

// buffNotifyID keys a buff-end notification by the exact set of ended buffs,
// so different buffs ending close together are not suppressed by cooldown.
func buffNotifyID(accountID uint64, ids []int) string {
	sorted := append([]int(nil), ids...)
	slices.Sort(sorted)
	parts := make([]string, len(sorted))
	for i, id := range sorted {
		parts[i] = strconv.Itoa(id)
	}
	return "bc/buff/" + strconv.FormatUint(accountID, 10) + "/" + strings.Join(parts, ",")
}

// notifyBuffsEnded reports buffs that ended between two overlay snapshots.
func (a *App) notifyBuffsEnded(prev, next bitcraft.Snapshot) {
	if prev.Static != int(bitcraft.StaticReady) || next.Static != int(bitcraft.StaticReady) {
		return
	}
	for _, e := range buffEndNotices(a.cfg.Get(), prev, next) {
		name := e.Username
		if name == "" {
			name = strconv.FormatUint(e.AccountID, 10)
		}
		a.notify(buffNotifyID(e.AccountID, e.IDs), notifyBuff,
			notice{account: name, buffIDs: e.IDs, buffNames: e.Names}, e.AccountID)
	}
}

func (a *App) testNotification() {
	a.showSystemNotification("bc/test", locales.AppTitle(), locales.TestNotificationBody(), 0)
}

// placeableNotice returns the notification kind and data for a grown
// placeable: ones that only disappear are worded as expired, others as grown.
// Without growth metadata the notice stays marked unknown so the history can
// reword it once the data is loaded.
func placeableNotice(st *bitcraft.Static, e bitcraft.Event, name string) (notifyKind, notice) {
	var known bool
	if st != nil {
		_, known = st.PlaceableGrowth[e.PlaceableID]
	}
	n := notice{account: name, placeableID: e.PlaceableID, count: e.Count, placeableUnknown: !known}
	if !known {
		return notifyPlaceable, n
	}
	if st.PlaceableExpires(e.PlaceableID) {
		return notifyPlaceableGone, n
	}
	return notifyPlaceable, n
}

// focusGame brings accountID's game window to the front, through focusGameFn
// in tests.
func (a *App) focusGame(accountID uint64) bool {
	if a.focusGameFn != nil {
		return a.focusGameFn(accountID)
	}
	return a.focusGameWindow(accountID)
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
		a.log.Info("no matching game window", "account", acc.Username, "candidates", candidates)
		return false
	}
	if activateGameWindow(target) {
		a.log.Info("focused game window", "account", acc.Username, "pid", target.PID, "owner", target.Owner, "sandbox", target.Sandbox)
		return true
	}
	a.log.Warn("game window focus failed", "account", acc.Username, "pid", target.PID, "owner", target.Owner, "sandbox", target.Sandbox)
	return false
}

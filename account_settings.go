package main

import (
	"github.com/egoist/mygo/ui"
)

// accountSignals holds one account's editable settings and panel state.
type accountSignals struct {
	open          *ui.Signal[bool]
	confirmRemove *ui.Signal[bool]
	confirmReset  *ui.Signal[bool]

	custom             *ui.Signal[bool]
	hasSaved           *ui.Signal[bool]
	resetting          bool
	notifyStamina      *ui.Signal[bool]
	notifyStaminaMin   *ui.Signal[float64]
	notifyHealth       *ui.Signal[bool]
	notifyHealthMin    *ui.Signal[float64]
	notifySatiation    *ui.Signal[bool]
	notifySatiationMin *ui.Signal[float64]
	notifyPassive      *ui.Signal[bool]
	notifyPlaceable    *ui.Signal[bool]
	notifyActive       *ui.Signal[bool]
	notifyTravel       *ui.Signal[bool]
	notifyTravelMin    *ui.Signal[int]
	notifyBuffs        *ui.Signal[bool]
	notifyIdle         *ui.Signal[bool]
	notifyIdleSeconds  *ui.Signal[int]
	notifyIdleSnooze   *ui.Signal[bool]
	notifySpawns       *ui.Signal[bool]
	showHealth         *ui.Signal[bool]
	showSatiation      *ui.Signal[bool]
	showCurrent        *ui.Signal[bool]
	showPassive        *ui.Signal[bool]
	showPlaceables     *ui.Signal[bool]
	showNotifyBadges   *ui.Signal[bool]
	detachedBottomUp   *ui.Signal[bool]
	showHistory        *ui.Signal[bool]
}

// accountSettingsState is what an account's settings watch compares.
type accountSettingsState struct {
	custom bool
	AccountSettings
}

func newAccountSignals(custom bool, v AccountSettings) *accountSignals {
	v = clampAccountSettings(v)
	return &accountSignals{
		open:               ui.NewSignal(false),
		confirmRemove:      ui.NewSignal(false),
		confirmReset:       ui.NewSignal(false),
		custom:             ui.NewSignal(custom),
		hasSaved:           ui.NewSignal(custom),
		notifyStamina:      ui.NewSignal(v.Notifications.Stamina),
		notifyStaminaMin:   ui.NewSignal(v.Notifications.StaminaMinUse),
		notifyHealth:       ui.NewSignal(v.Notifications.Health),
		notifyHealthMin:    ui.NewSignal(v.Notifications.HealthMinLoss),
		notifySatiation:    ui.NewSignal(v.Notifications.Satiation),
		notifySatiationMin: ui.NewSignal(v.Notifications.SatiationThreshold),
		notifyPassive:      ui.NewSignal(v.Notifications.Passive),
		notifyPlaceable:    ui.NewSignal(v.Notifications.Placeable),
		notifyActive:       ui.NewSignal(v.Notifications.Active),
		notifyTravel:       ui.NewSignal(v.Notifications.Travel),
		notifyTravelMin:    ui.NewSignal(v.Notifications.TravelMinDistance),
		notifyBuffs:        ui.NewSignal(v.Notifications.Buffs),
		notifyIdle:         ui.NewSignal(v.Notifications.Idle),
		notifyIdleSeconds:  ui.NewSignal(v.Notifications.IdleSeconds),
		notifyIdleSnooze:   ui.NewSignal(v.Notifications.IdleSnooze),
		notifySpawns:       ui.NewSignal(v.Notifications.Spawns),
		showHealth:         ui.NewSignal(v.Display.Health),
		showSatiation:      ui.NewSignal(v.Display.Satiation),
		showCurrent:        ui.NewSignal(v.Display.Current),
		showPassive:        ui.NewSignal(v.Display.Passive),
		showPlaceables:     ui.NewSignal(v.Display.Placeables),
		showNotifyBadges:   ui.NewSignal(v.Display.NotifyBadges),
		detachedBottomUp:   ui.NewSignal(v.Display.DetachedBottomUp),
		showHistory:        ui.NewSignal(v.ShowHistory),
	}
}

func (s *accountSignals) state() accountSettingsState {
	return accountSettingsState{
		custom: s.custom.Get(),
		AccountSettings: AccountSettings{
			Notifications: AccountNotificationPrefs{
				Stamina:            s.notifyStamina.Get(),
				StaminaMinUse:      s.notifyStaminaMin.Get(),
				Health:             s.notifyHealth.Get(),
				HealthMinLoss:      s.notifyHealthMin.Get(),
				Satiation:          s.notifySatiation.Get(),
				SatiationThreshold: s.notifySatiationMin.Get(),
				Passive:            s.notifyPassive.Get(),
				Placeable:          s.notifyPlaceable.Get(),
				Active:             s.notifyActive.Get(),
				Travel:             s.notifyTravel.Get(),
				TravelMinDistance:  s.notifyTravelMin.Get(),
				Buffs:              s.notifyBuffs.Get(),
				Idle:               s.notifyIdle.Get(),
				IdleSeconds:        s.notifyIdleSeconds.Get(),
				IdleSnooze:         s.notifyIdleSnooze.Get(),
				Spawns:             s.notifySpawns.Get(),
			},
			Display: AccountDisplayPrefs{
				Health:           s.showHealth.Get(),
				Satiation:        s.showSatiation.Get(),
				Current:          s.showCurrent.Get(),
				Passive:          s.showPassive.Get(),
				Placeables:       s.showPlaceables.Get(),
				NotifyBadges:     s.showNotifyBadges.Get(),
				DetachedBottomUp: s.detachedBottomUp.Get(),
			},
			ShowHistory: s.showHistory.Get(),
		},
	}
}

func (s *accountSignals) statePeek() accountSettingsState {
	return ui.Untrack(s.state)
}

// load replaces the editable values, keeping whether custom settings are on.
func (s *accountSignals) load(v AccountSettings) {
	v = clampAccountSettings(v)
	s.notifyStamina.Set(v.Notifications.Stamina)
	s.notifyStaminaMin.Set(v.Notifications.StaminaMinUse)
	s.notifyHealth.Set(v.Notifications.Health)
	s.notifyHealthMin.Set(v.Notifications.HealthMinLoss)
	s.notifySatiation.Set(v.Notifications.Satiation)
	s.notifySatiationMin.Set(v.Notifications.SatiationThreshold)
	s.notifyPassive.Set(v.Notifications.Passive)
	s.notifyPlaceable.Set(v.Notifications.Placeable)
	s.notifyActive.Set(v.Notifications.Active)
	s.notifyTravel.Set(v.Notifications.Travel)
	s.notifyTravelMin.Set(v.Notifications.TravelMinDistance)
	s.notifyBuffs.Set(v.Notifications.Buffs)
	s.notifyIdle.Set(v.Notifications.Idle)
	s.notifyIdleSeconds.Set(v.Notifications.IdleSeconds)
	s.notifyIdleSnooze.Set(v.Notifications.IdleSnooze)
	s.notifySpawns.Set(v.Notifications.Spawns)
	s.showHealth.Set(v.Display.Health)
	s.showSatiation.Set(v.Display.Satiation)
	s.showCurrent.Set(v.Display.Current)
	s.showPassive.Set(v.Display.Passive)
	s.showPlaceables.Set(v.Display.Placeables)
	s.showNotifyBadges.Set(v.Display.NotifyBadges)
	s.detachedBottomUp.Set(v.Display.DetachedBottomUp)
	s.showHistory.Set(v.ShowHistory)
}

// accountSignalsFor returns id's editable settings, seeded from its saved
// custom settings or from the globals on first use.
func (a *App) accountSignalsFor(id uint64) *accountSignals {
	if s, ok := a.accountPrefs[id]; ok {
		return s
	}
	cfg := a.cfg.Get()
	if saved, ok := cfg.AccountPrefs[id]; ok {
		s := newAccountSignals(true, saved)
		a.accountPrefs[id] = s
		return s
	}
	s := newAccountSignals(false, a.globalAccountSettingsPeek())
	if _, ok := cfg.DisabledAccountPrefs[id]; ok {
		s.hasSaved.Set(true)
	}
	a.accountPrefs[id] = s
	return s
}

func (a *App) globalAccountSettingsPeek() AccountSettings {
	return AccountSettings{
		Notifications: AccountNotificationPrefs{
			Stamina:            a.notifyStamina.Peek(),
			StaminaMinUse:      a.notifyStaminaMinUse.Peek(),
			Health:             a.notifyHealth.Peek(),
			HealthMinLoss:      a.notifyHealthMinLoss.Peek(),
			Satiation:          a.notifySatiation.Peek(),
			SatiationThreshold: a.notifySatiationMin.Peek(),
			Passive:            a.notifyPassive.Peek(),
			Placeable:          a.notifyPlaceable.Peek(),
			Active:             a.notifyActive.Peek(),
			Travel:             a.notifyTravel.Peek(),
			TravelMinDistance:  a.notifyTravelMin.Peek(),
			Buffs:              a.notifyBuffs.Peek(),
			Idle:               a.notifyIdle.Peek(),
			IdleSeconds:        a.notifyIdleSeconds.Peek(),
			IdleSnooze:         a.notifyIdleSnooze.Peek(),
			Spawns:             a.notifySpawns.Peek(),
		},
		Display: AccountDisplayPrefs{
			Health:           a.showHealth.Peek(),
			Satiation:        a.showSatiation.Peek(),
			Current:          a.showCurrent.Peek(),
			Passive:          a.showPassive.Peek(),
			Placeables:       a.showPlaceables.Peek(),
			NotifyBadges:     a.showNotifyBadges.Peek(),
			DetachedBottomUp: a.detachedBottomUp != nil && a.detachedBottomUp.Peek(),
		},
		ShowHistory: true,
	}
}

// accountShowsHistory reports whether id's notifications appear in the
// history window. Accounts without custom settings always show them. It does
// not create missing account state.
func (a *App) accountShowsHistory(id uint64) bool {
	if s, ok := a.accountPrefs[id]; ok {
		if !s.custom.Get() {
			return true
		}
		return s.showHistory.Get()
	}
	if a.cfg != nil {
		if saved, ok := a.cfg.Get().AccountPrefs[id]; ok {
			return saved.ShowHistory
		}
	}
	return true
}

// accountSettingsChanged persists custom settings and updates effective
// settings when the account switches between global and custom values.
func (a *App) accountSettingsChanged(id uint64, s *accountSignals, cur, prev accountSettingsState) {
	if !cur.custom {
		if !prev.custom {
			return
		}
		if s.resetting {
			s.resetting = false
			s.hasSaved.Set(false)
			a.cfg.Update(func(c *Config) { c.resetAccountPrefs(id) })
		} else {
			v := clampAccountSettings(prev.AccountSettings)
			s.hasSaved.Set(true)
			a.cfg.Update(func(c *Config) { c.disableAccountPrefs(id, v) })
		}
		s.load(a.globalAccountSettingsPeek())
		a.applyAccountSettings(id, s)
		return
	}
	if !prev.custom {
		if saved, ok := a.cfg.Get().DisabledAccountPrefs[id]; ok {
			s.load(saved)
		}
	}
	a.applyAccountSettings(id, s)
}

// applyAccountSettings saves id's active custom settings and updates what the
// overlay fetches and shows.
func (a *App) applyAccountSettings(id uint64, s *accountSignals) {
	var next *AccountSettings
	if st := s.statePeek(); st.custom {
		v := clampAccountSettings(st.AccountSettings)
		next = &v
		s.hasSaved.Set(true)
	}
	a.cfg.Update(func(c *Config) { c.setAccountPrefs(id, next) })
	a.refreshFetch()
	a.refreshNotifyBadges()
	if !a.accountDisplayPeek(id).Passive {
		a.closePassiveWindow(id)
	}
}

func (a *App) deleteAccountSettings(id uint64) {
	a.closePassiveWindow(id)
	a.removeDetachedAccount(id)
	delete(a.accountPrefs, id)
	a.removeHistoryForAccount(id)
	a.cfg.Update(func(c *Config) { c.resetAccountPrefs(id) })
	a.notifyMu.Lock()
	delete(a.recentNotify, id)
	a.notifyMu.Unlock()
	a.refreshFetch()
	a.refreshNotifyBadges()
}

func (a *App) resetAccountSettings(id uint64, s *accountSignals) {
	if s.custom.Peek() {
		s.resetting = true
		s.custom.Set(false)
		return
	}
	a.cfg.Update(func(c *Config) { c.resetAccountPrefs(id) })
	s.hasSaved.Set(false)
}

// accountDisplayFor returns id's effective card display settings, following
// the global switches unless the account uses custom settings.
func (a *App) accountDisplayFor(id uint64) AccountDisplayPrefs {
	s := a.accountSignalsFor(id)
	if !s.custom.Get() {
		return AccountDisplayPrefs{
			Health:           a.showHealth.Get(),
			Satiation:        a.showSatiation.Get(),
			Current:          a.showCurrent.Get(),
			Passive:          a.showPassive.Get(),
			Placeables:       a.showPlaceables.Get(),
			NotifyBadges:     a.showNotifyBadges.Get(),
			DetachedBottomUp: a.detachedBottomUp != nil && a.detachedBottomUp.Get(),
		}
	}
	return AccountDisplayPrefs{
		Health:           s.showHealth.Get(),
		Satiation:        s.showSatiation.Get(),
		Current:          s.showCurrent.Get(),
		Passive:          s.showPassive.Get(),
		Placeables:       s.showPlaceables.Get(),
		NotifyBadges:     s.showNotifyBadges.Get(),
		DetachedBottomUp: s.detachedBottomUp.Get(),
	}
}

func (a *App) accountDisplayPeek(id uint64) AccountDisplayPrefs {
	return ui.Untrack(func() AccountDisplayPrefs { return a.accountDisplayFor(id) })
}

// syncInheritedAccountSettings keeps accounts without custom settings in step
// with the global values, so turning custom settings on starts from them.
func (a *App) syncInheritedAccountSettings() {
	g := a.globalAccountSettingsPeek()
	for _, s := range a.accountPrefs {
		if !s.custom.Peek() {
			s.load(g)
		}
	}
}

// refreshNotifyBadges updates which accounts record badges and drops stored
// badges for accounts whose effective setting no longer shows them.
func (a *App) refreshNotifyBadges() {
	on := make(map[uint64]bool)
	for id := range a.accountPrefs {
		if a.accountDisplayPeek(id).NotifyBadges {
			on[id] = true
		}
	}
	a.setBadgeAccounts(on)
}

package main

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

// persistPrefsSoon coalesces the writes of a slider drag; stop flushes the
// last value on quit.
func (a *App) persistPrefsSoon() {
	if a.persistScheduled {
		return
	}
	a.persistScheduled = true
	if a.overlayCtx == nil {
		a.persistScheduled = false
		a.persistPrefs()
		return
	}
	a.overlayCtx.After(300*time.Millisecond, func() {
		a.persistScheduled = false
		a.persistPrefs()
	})
}

func (a *App) persistPrefs() {
	players := a.playerShortcutValues()
	a.cfg.Update(func(c *Config) {
		c.Panel.Opacity = a.opacity.Peek()
		c.Panel.HistoryOpacity = a.historyOpacity.Peek()
		c.Panel.HistoryBottomUp = a.historyBottomUp.Peek()
		c.Panel.HistoryOpenOnStart = a.historyOpenOnStart.Peek()
		c.Panel.DetachedBottomUp = a.detachedBottomUp.Peek()
		c.Panel.AlwaysOnTop = a.alwaysOnTop.Peek()
		c.Panel.Locked = a.locked.Peek()
		c.Panel.Health = a.showHealth.Peek()
		c.Panel.Satiation = a.showSatiation.Peek()
		c.Panel.HideOffline = a.hideOffline.Peek()
		c.Panel.Ping = a.showPing.Peek()
		c.Panel.ShowCurrent = a.showCurrent.Peek()
		c.Panel.ShowPassive = a.showPassive.Peek()
		c.Panel.ShowPlaceables = a.showPlaceables.Peek()
		c.Panel.ShowNotifyBadges = a.showNotifyBadges.Peek()
		c.Panel.ShowGameFocus = a.showGameFocus.Peek()
		c.Notifications = NotificationPrefs{
			Stamina:               a.notifyStamina.Peek(),
			StaminaMinUse:         clampPercent(a.notifyStaminaMinUse.Peek()),
			Health:                a.notifyHealth.Peek(),
			HealthMinLoss:         clampPercent(a.notifyHealthMinLoss.Peek()),
			Satiation:             a.notifySatiation.Peek(),
			SatiationThreshold:    clampPercent(a.notifySatiationMin.Peek()),
			Passive:               a.notifyPassive.Peek(),
			Placeable:             a.notifyPlaceable.Peek(),
			Active:                a.notifyActive.Peek(),
			Travel:                a.notifyTravel.Peek(),
			TravelMinDistance:     clampTravelMinDistance(a.notifyTravelMin.Peek()),
			Buffs:                 a.notifyBuffs.Peek(),
			Idle:                  a.notifyIdle.Peek(),
			IdleSeconds:           clampIdleSeconds(a.notifyIdleSeconds.Peek()),
			IdleSnooze:            a.notifyIdleSnooze.Peek(),
			NotifyCooldownSeconds: clampNotifyCooldownSeconds(a.notifyCooldown.Peek()),
			Spawns:                a.notifySpawns.Peek(),
			SilencedSpawns:        append([]string(nil), a.spawnSilenced.Peek()...),
			SilencedBuffs:         append([]string(nil), a.buffSilenced.Peek()...),
			SilencedPlaceables:    append([]string(nil), a.placeableSilenced.Peek()...),
			FocusGame:             a.notifyFocus.Peek(),
		}
		c.Shortcuts = ShortcutsPrefs{
			Overlay:         shortcutSignalPeek(a.shortcutOverlay).Accelerator(),
			Settings:        shortcutSignalPeek(a.shortcutSettings).Accelerator(),
			History:         shortcutSignalPeek(a.shortcutHistory).Accelerator(),
			Lock:            shortcutSignalPeek(a.shortcutLock).Accelerator(),
			UnlockMods:      shortcutStringPeek(a.unlockMods),
			CardFocusClick:  shortcutStringPeek(a.cardFocusClick),
			CardDetachClick: shortcutStringPeek(a.cardDetachClick),
			SwitchWindow:    shortcutStringPeek(a.switchWindowShortcut),
			Players:         players,
		}
		c.Locale = a.locale.Peek()
		c.GameLocale = a.gameLocale.Peek()
	})
}

func (a *App) applyPrefs(p, prev prefs) {
	if a.overlay != nil {
		a.overlay.SetAlwaysOnTop(p.alwaysOnTop)
	}
	if a.notifyHistoryWin != nil {
		a.notifyHistoryWin.SetAlwaysOnTop(p.alwaysOnTop)
	}
	a.setPassiveWindowsAlwaysOnTop(p.alwaysOnTop)
	a.setDetachedWindowsAlwaysOnTop(p.alwaysOnTop)
	a.historyOpacity.Set(p.historyOpacity)
	a.historyBottomUp.Set(p.historyBottomUp)
	a.historyOpenOnStart.Set(p.historyOpenOnStart)
	a.detachedBottomUp.Set(p.detachedBottomUp)
	a.applyLock(p.locked)
	if a.locale.Peek() != p.locale {
		a.locale.Set(p.locale)
	}
	// SetLocale redraws every window and writes its own locale file, so call
	// it only when the language actually changed.
	if p.locale != prev.locale {
		mygo.App.SetLocale(p.locale)
	}
	a.hideOffline.Set(p.hideOffline)
	a.showPing.Set(p.showPing)
	a.showCurrent.Set(p.showCurrent)
	a.showPassive.Set(p.showPassive)
	a.showPlaceables.Set(p.showPlaceables)
	a.showGameFocus.Set(p.showGameFocus)
	if p.showNotifyBadges != prev.showNotifyBadges {
		a.refreshNotifyBadges()
	}
	if p.showPing != prev.showPing {
		a.setPingInterval()
	}
	if p.gameLocale != prev.gameLocale {
		a.gameLocale.Set(p.gameLocale)
		a.hub.SetGameLocale(p.gameLocale)
		a.syncHistoryStatic()
	}
	if p.shortcuts != prev.shortcuts {
		if p.shortcuts.unlockMods != prev.shortcuts.unlockMods {
			if a.unlockMods != nil {
				a.unlockMods.Set(p.shortcuts.unlockMods)
			}
			a.unlockMask.Store(uint32(shortcutModifiers(p.shortcuts.unlockMods)))
		}
		if p.shortcuts.cardFocusClick != prev.shortcuts.cardFocusClick {
			if a.cardFocusClick != nil {
				a.cardFocusClick.Set(p.shortcuts.cardFocusClick)
			}
			a.cardLayerFocusMask.Store(uint32(cardLayerGestureMods(p.shortcuts.cardFocusClick)))
		}
		if p.shortcuts.cardDetachClick != prev.shortcuts.cardDetachClick {
			if a.cardDetachClick != nil {
				a.cardDetachClick.Set(p.shortcuts.cardDetachClick)
			}
			a.cardLayerDetachMask.Store(uint32(cardLayerGestureMods(p.shortcuts.cardDetachClick)))
		}
		if p.shortcuts.switchWindow != prev.shortcuts.switchWindow && a.switchWindowShortcut != nil {
			a.switchWindowShortcut.Set(p.shortcuts.switchWindow)
		}
		a.applyHotkeys()
	}
	a.syncInheritedAccountSettings()
	a.persistPrefsSoon()
	visible := visibleAccounts(a.snap.Peek().Accounts, p.hideOffline, a.cfg.Get().DetachedAccounts)
	a.visible.Set(visible)
	a.refreshFetch()
	a.closeHiddenPassiveWindows()
}

// fetchOptions selects the relay table groups the current display switches
// and notifications need.
func (a *App) fetchOptions() bitcraft.Fetch {
	spawns := a.notifySpawns.Peek()
	f := bitcraft.Fetch{
		Health:     a.showHealth.Peek() || a.notifyHealth.Peek(),
		Satiation:  a.showSatiation.Peek() || a.notifySatiation.Peek(),
		Current:    a.showCurrent.Peek() || a.notifyActive.Peek(),
		Passive:    a.showPassive.Peek() || a.notifyPassive.Peek(),
		Placeables: a.showPlaceables.Peek() || a.notifyPlaceable.Peek() || spawns,
		Spawns:     spawns,
	}
	for _, s := range a.accountPrefs {
		if !s.custom.Peek() {
			continue
		}
		st := s.statePeek()
		f.Health = f.Health || st.Display.Health || st.Notifications.Health
		f.Satiation = f.Satiation || st.Display.Satiation || st.Notifications.Satiation
		f.Current = f.Current || st.Display.Current || st.Notifications.Active
		f.Passive = f.Passive || st.Display.Passive || st.Notifications.Passive
		if st.Notifications.Spawns {
			spawns = true
		}
		f.Placeables = f.Placeables || st.Display.Placeables || st.Notifications.Placeable
	}
	if spawns {
		f.Placeables = true
		f.Spawns = true
	}
	return f
}

// refreshFetch keeps relay subscriptions limited to what the display
// switches and notifications need.
func (a *App) refreshFetch() {
	f := a.fetchOptions()
	if a.hub != nil {
		a.hub.SetFetch(f)
	}
	// Health rows stop arriving while both switches are off, so an old alert
	// flag cannot be re-armed by a full-heal event that never came.
	if !f.Health {
		a.healthMu.Lock()
		clear(a.healthAlerted)
		a.healthMu.Unlock()
	}
	if !f.Satiation {
		a.satiationMu.Lock()
		clear(a.satiationAlerted)
		a.satiationMu.Unlock()
	}
}

func (a *App) setPingInterval() {
	every := 30 * time.Second
	if a.showPing.Peek() {
		every = 5 * time.Second
	}
	if a.hub != nil {
		a.hub.SetPingInterval(every)
	}
}

package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

// windowKeySignal returns the stable edit signal for one account's manual
// window key, seeded from its saved value on first use.
func (a *App) windowKeySignal(id uint64, current string) *ui.Signal[string] {
	if sig, ok := a.windowKeys[id]; ok {
		return sig
	}
	sig := ui.NewSignal(current)
	a.windowKeys[id] = sig
	return sig
}

func (a *App) setWindowKey(id uint64, key string) {
	a.hub.SetAccountWindowKey(id, strings.TrimSpace(key))
}

// onSearchChange drops results that no longer match the field. The sequence
// bump also discards a lookup that was already running.
func (a *App) onSearchChange() {
	a.clearSearch()
}

// clearSearch forgets the current search and any lookup still running.
func (a *App) clearSearch() {
	a.searchSeq.Add(1)
	a.searchPending = ""
	a.searchResults.Set(nil)
	a.searchError.Set("")
	a.searching.Set(false)
	a.searched.Set(false)
}

// resetSearch empties the field and its results.
func (a *App) resetSearch() {
	a.searchQuery.Set("")
	a.clearSearch()
}

func (a *App) searchPlayers() {
	q := strings.TrimSpace(a.searchQuery.Peek())
	if len(q) < 2 {
		a.searchError.Set(locales.SearchHint())
		a.searchResults.Set(nil)
		return
	}
	// One lookup at a time plus one queued, and no more than one per second:
	// a held Enter key must not hammer the community relay.
	if a.searchRunning {
		a.searchPending = q
		return
	}
	if time.Since(a.searchLast) < time.Second {
		return
	}
	a.startSearch(q)
}

func (a *App) startSearch(q string) {
	a.searchRunning = true
	a.searchLast = time.Now()
	seq := a.searchSeq.Add(1)
	a.searching.Set(true)
	a.searched.Set(false)
	a.searchError.Set("")
	a.searchResults.Set(nil)
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 25*time.Second)
		defer cancel()
		players, err := a.hub.Search(ctx, q)
		current := a.searchSeq.Load() == seq
		mygo.RunOnMain(func() {
			a.searchRunning = false
			if current {
				a.searching.Set(false)
				a.searched.Set(true)
				if err != nil {
					a.searchError.Set(locales.SearchFailed(err.Error()))
				} else {
					a.searchResults.Set(players)
				}
			}
			if a.searchPending != "" {
				next := a.searchPending
				a.searchPending = ""
				a.startSearch(next)
			}
		})
	}()
}

func (a *App) addPlayer(p bitcraft.Player) {
	if a.hub.AddAccount(p) {
		a.accountSignalsFor(p.EntityID.Uint64())
		a.refreshNotifyBadges()
	}
}

func (a *App) removePlayer(id uint64) {
	delete(a.windowKeys, id)
	a.deleteAccountSettings(id)
	a.hub.RemoveAccount(id)
}

func (a *App) isTracked(id uint64) bool {
	var accounts []bitcraft.AccountView
	if a.accounts != nil {
		accounts = a.accounts.Get()
	} else {
		accounts = a.snap.Get().Accounts
	}
	for _, acc := range accounts {
		if acc.EntityID == id {
			return true
		}
	}
	return false
}

//go:build !windows

package main

import (
	"errors"

	"github.com/egoist/mygo"
)

func (a *App) setupNotifications() {}

func (a *App) showSystemNotification(id, title, body string, accountID uint64) {
	n := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: title, Body: body})
	n.OnClick(func() { a.notificationClicked(accountID) })
	if err := n.Show(); err != nil && !errors.Is(err, mygo.ErrNotificationsDenied) {
		a.log.Warn("notification failed", "err", err)
	} else if err == nil {
		a.log.Info("notification shown", "id", id)
	}
}

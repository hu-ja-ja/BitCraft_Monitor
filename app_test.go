package main

import (
	"testing"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
)

func TestTravelDue(t *testing.T) {
	now := time.Now()
	account := func(travel *bitcraft.Travel) bitcraft.AccountView {
		return bitcraft.AccountView{EntityID: 7, Connected: true, HasData: true, Online: true, Travel: travel}
	}
	ended := account(&bitcraft.Travel{Walking: true, EndsAt: now.Add(-time.Second)})
	stopped := account(nil)

	pending := map[uint64]time.Time{}
	if due := travelDue([]bitcraft.AccountView{ended}, []bitcraft.AccountView{stopped}, now, pending); len(due) != 0 {
		t.Fatalf("due at once = %v", due)
	}
	if _, ok := pending[7]; !ok {
		t.Fatal("pending not queued")
	}
	if due := travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{stopped}, now.Add(time.Second), pending); len(due) != 0 {
		t.Fatalf("due inside grace = %v", due)
	}
	if due := travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{stopped}, now.Add(3*time.Second), pending); len(due) != 1 || due[0] != 7 {
		t.Fatalf("due after grace = %v", due)
	}

	// A new leg inside the grace cancels the pending notification.
	pending = map[uint64]time.Time{}
	travelDue([]bitcraft.AccountView{ended}, []bitcraft.AccountView{stopped}, now, pending)
	walking := account(&bitcraft.Travel{Walking: true, EndsAt: now.Add(10 * time.Second)})
	travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{walking}, now.Add(time.Second), pending)
	if len(pending) != 0 {
		t.Fatalf("pending after resume = %v", pending)
	}

	// A walk that ends early (mount, dismount, cancel) is not an arrival.
	pending = map[uint64]time.Time{}
	early := account(&bitcraft.Travel{Walking: true, EndsAt: now.Add(10 * time.Second)})
	if due := travelDue([]bitcraft.AccountView{early}, []bitcraft.AccountView{stopped}, now, pending); len(due) != 0 || len(pending) != 0 {
		t.Fatalf("early stop = %v, pending = %v", due, pending)
	}

	// Going offline cancels the pending notification.
	pending = map[uint64]time.Time{}
	travelDue([]bitcraft.AccountView{ended}, []bitcraft.AccountView{stopped}, now, pending)
	offline := stopped
	offline.Online = false
	travelDue([]bitcraft.AccountView{stopped}, []bitcraft.AccountView{offline}, now.Add(time.Second), pending)
	if len(pending) != 0 {
		t.Fatalf("pending after offline = %v", pending)
	}
}

func TestTravelEnded(t *testing.T) {
	now := time.Now()
	if travelEnded(nil, now) {
		t.Error("nil travel ended")
	}
	if travelEnded(&bitcraft.Travel{Walking: true, EndsAt: now.Add(time.Second)}, now) {
		t.Error("walking leg ended early")
	}
	if !travelEnded(&bitcraft.Travel{Walking: true, EndsAt: now.Add(-time.Second)}, now) {
		t.Error("finished leg not detected")
	}
	if travelEnded(&bitcraft.Travel{Walking: false, EndsAt: now.Add(-time.Second)}, now) {
		t.Error("stopped travel ended")
	}
}

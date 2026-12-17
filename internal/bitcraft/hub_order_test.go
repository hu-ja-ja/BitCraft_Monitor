package bitcraft

import (
	"io"
	"log/slog"
	"slices"
	"testing"
)

func accountIDs(accounts []Account) []uint64 {
	ids := make([]uint64, len(accounts))
	for i, a := range accounts {
		ids[i] = a.EntityID
	}
	return ids
}

func TestMoveAccountReordersAndPersists(t *testing.T) {
	h := NewHub(nil, slog.New(slog.NewTextHandler(io.Discard, nil)), t.TempDir())
	h.accounts = []Account{{EntityID: 1}, {EntityID: 2}, {EntityID: 3}}
	var saved [][]uint64
	h.SetPersist(func(accounts []Account) {
		saved = append(saved, accountIDs(accounts))
	})

	if !h.MoveAccount(1, 2) {
		t.Fatal("moving first account to the end reported no change")
	}
	if got := accountIDs(h.accounts); !slices.Equal(got, []uint64{2, 3, 1}) {
		t.Fatalf("accounts after move to end = %v", got)
	}
	if !h.MoveAccount(3, 0) {
		t.Fatal("moving middle account to the front reported no change")
	}
	if got := accountIDs(h.accounts); !slices.Equal(got, []uint64{3, 2, 1}) {
		t.Fatalf("accounts after move to front = %v", got)
	}
	if h.MoveAccount(3, 0) {
		t.Fatal("moving account to its own place reported a change")
	}
	if h.MoveAccount(99, 0) {
		t.Fatal("moving an unknown account reported a change")
	}
	if !h.MoveAccount(2, 99) {
		t.Fatal("moving past the end reported no change")
	}
	if got := accountIDs(h.accounts); !slices.Equal(got, []uint64{3, 1, 2}) {
		t.Fatalf("accounts after clamped move = %v", got)
	}
	wantSaved := [][]uint64{{2, 3, 1}, {3, 2, 1}, {3, 1, 2}}
	if len(saved) != len(wantSaved) {
		t.Fatalf("persisted %d orders, want %d: %v", len(saved), len(wantSaved), saved)
	}
	for i, want := range wantSaved {
		if !slices.Equal(saved[i], want) {
			t.Fatalf("saved[%d] = %v, want %v", i, saved[i], want)
		}
	}
}

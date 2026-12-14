package bitcraft

import (
	"strings"
	"testing"
)

func TestParseGameText(t *testing.T) {
	const csv = `index,source,translation,validated
1,"Hex Coin",Hexコイン,
2,"A, B","C
D",
3,Hex Coin,duplicate,
4,Empty,,
`
	m, err := parseGameText(strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	if got := m["Hex Coin"]; got != "Hexコイン" {
		t.Fatalf("Hex Coin = %q", got)
	}
	if got := m["A, B"]; got != "C\nD" {
		t.Fatalf("A, B = %q", got)
	}
	if _, ok := m["Empty"]; ok {
		t.Fatal("empty translation kept")
	}
}

func TestGameLocales(t *testing.T) {
	if !ValidGameLocale("jp") || !ValidGameLocale("en") {
		t.Fatal("known locale rejected")
	}
	if ValidGameLocale("ja") || ValidGameLocale("ko") {
		t.Fatal("unknown locale accepted")
	}
	if got := GameLocaleTag("jp"); got != "ja" {
		t.Fatalf("jp tag = %q", got)
	}
}

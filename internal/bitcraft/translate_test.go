package bitcraft

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

func TestParseGameText(t *testing.T) {
	const csv = `index,source,translation,validated
1,"Hex Coin",Hexコイン,
2,"A, B","C
D",
3,Hex Coin,duplicate,
4,Empty,,
`
	g, err := parseGameText(strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	if got := g.bySource["Hex Coin"]; got != "Hexコイン" {
		t.Fatalf("Hex Coin = %q", got)
	}
	if got := g.bySource["A, B"]; got != "C\nD" {
		t.Fatalf("A, B = %q", got)
	}
	if _, ok := g.bySource["Empty"]; ok {
		t.Fatal("empty translation kept")
	}
	if got := g.sourceAt[1]; got != "Hex Coin" {
		t.Fatalf("source at 1 = %q", got)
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

func TestTranslationCorrectionsOverrideGameText(t *testing.T) {
	h := &Hub{
		textLocale: "jp",
		textBase: &gameText{
			locale:   "jp",
			bySource: map[string]string{"Lost Construction Power": "建築パワー喪失"},
			sourceAt: map[int]string{23633: "Lost Construction Power"},
		},
	}
	insert := func(id, index int, translation string) relay.TableUpdate {
		return relay.TableUpdate{Table: "translation_corrections", Inserts: []relay.Row{{
			"id":           json.Number(strconv.Itoa(id)),
			"string_index": json.Number(strconv.Itoa(index)),
			"lang":         "jp",
			"translation":  translation,
		}}}
	}

	if !h.applyTranslationCorrections(insert(1, 23633, "失われし建築パワー"), false) {
		t.Fatal("correction not applied")
	}
	if got := h.text["Lost Construction Power"]; got != "失われし建築パワー" {
		t.Fatalf("translation = %q", got)
	}

	// A blank correction falls back to the CSV, as in the game.
	h.applyTranslationCorrections(insert(1, 23633, " "), false)
	if got := h.text["Lost Construction Power"]; got != "建築パワー喪失" {
		t.Fatalf("blank correction = %q", got)
	}

	// Unknown CSV indices and other languages do not change this locale.
	h.applyTranslationCorrections(insert(2, 99999, "unknown"), false)
	h.applyTranslationCorrections(relay.TableUpdate{Inserts: []relay.Row{{
		"id": json.Number("3"), "string_index": json.Number("23633"),
		"lang": "de", "translation": "deutsch",
	}}}, false)
	if got := h.text["Lost Construction Power"]; got != "建築パワー喪失" {
		t.Fatalf("unrelated correction changed text: %q", got)
	}
}

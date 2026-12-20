package bitcraft

import (
	"context"
	"strings"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

type translationCorrection struct {
	lang        string
	stringIndex int
	translation string
}

// SetGameLocale switches the language of displayed game names. English is
// the source text; other languages load their CSV in the background.
func (h *Hub) SetGameLocale(locale string) {
	if locale == "" {
		locale = "en"
	}
	seq := h.textSeq.Add(1)
	if locale == "en" || !ValidGameLocale(locale) {
		h.textMu.Lock()
		h.text = nil
		h.textBase = nil
		h.textLocale = locale
		h.textMu.Unlock()
		h.rebuildStatic()
		return
	}
	h.textMu.Lock()
	h.textLocale = locale
	h.textMu.Unlock()
	ctx := h.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		g := LoadGameText(ctx, h.api.HTTP, h.cacheDir, locale, h.log)
		if h.textSeq.Load() != seq {
			return
		}
		h.textMu.Lock()
		if h.textLocale == locale {
			if g == nil {
				h.textBase = nil
				h.text = nil
			} else {
				h.textBase = g
				h.mergeTextLocked()
			}
		}
		h.textMu.Unlock()
		h.rebuildStatic()
	}()
}

// applyTranslationCorrections folds the global translation_corrections table
// into the current locale's text. A snapshot replaces the stored rows; live
// updates delete by id before inserting so an update's old and new rows in
// the same batch keep the new one.
func (h *Hub) applyTranslationCorrections(t relay.TableUpdate, replace bool) bool {
	h.textMu.Lock()
	if h.textCorrections == nil {
		h.textCorrections = map[uint64]translationCorrection{}
	}
	changed := false
	if replace {
		for _, c := range h.textCorrections {
			if c.lang == h.textLocale {
				changed = true
				break
			}
		}
		clear(h.textCorrections)
	}
	for _, id := range t.Deletes {
		if c, ok := h.textCorrections[id]; ok {
			if c.lang == h.textLocale {
				changed = true
			}
			delete(h.textCorrections, id)
		}
	}
	for _, row := range t.Inserts {
		id, c, ok := parseTranslationCorrection(row)
		if !ok {
			continue
		}
		if old, ok := h.textCorrections[id]; ok && old.lang == h.textLocale {
			changed = true
		}
		if strings.TrimSpace(c.translation) == "" {
			delete(h.textCorrections, id)
			continue
		}
		h.textCorrections[id] = c
		if c.lang == h.textLocale {
			changed = true
		}
	}
	if changed && h.textBase != nil && h.textBase.locale == h.textLocale {
		h.mergeTextLocked()
	}
	h.textMu.Unlock()
	return changed
}

func parseTranslationCorrection(row relay.Row) (uint64, translationCorrection, bool) {
	id, ok := relay.ToUint64(row["id"])
	if !ok {
		return 0, translationCorrection{}, false
	}
	index, ok := relay.ToInt(row["string_index"])
	if !ok || index <= 0 {
		return 0, translationCorrection{}, false
	}
	lang, ok := row["lang"].(string)
	if !ok || lang == "" {
		return 0, translationCorrection{}, false
	}
	translation, ok := row["translation"].(string)
	if !ok {
		return 0, translationCorrection{}, false
	}
	return id, translationCorrection{lang: lang, stringIndex: index, translation: translation}, true
}

// mergeTextLocked builds the source->translation map from the CSV plus the
// current locale's remote corrections. The base locale check keeps the old
// language visible while a new CSV is still loading.
func (h *Hub) mergeTextLocked() {
	if h.textBase == nil || h.textBase.locale != h.textLocale {
		return
	}
	m := make(map[string]string, len(h.textBase.bySource))
	for source, translation := range h.textBase.bySource {
		m[source] = translation
	}
	for _, c := range h.textCorrections {
		if c.lang != h.textLocale || strings.TrimSpace(c.translation) == "" {
			continue
		}
		if source, ok := h.textBase.sourceAt[c.stringIndex]; ok {
			m[source] = c.translation
		}
	}
	h.text = m
}

func (h *Hub) translate(s string) string {
	if s == "" {
		return s
	}
	h.textMu.Lock()
	defer h.textMu.Unlock()
	if h.text == nil {
		return s
	}
	if t, ok := h.text[s]; ok {
		return t
	}
	return s
}

// rebuildStatic derives the displayed static data with the current language.
// The English copy stays untouched so it can be cached and refreshed.
func (h *Hub) rebuildStatic() {
	h.staticRebuild.Lock()
	defer h.staticRebuild.Unlock()
	h.staticMu.Lock()
	base := h.static
	h.staticMu.Unlock()
	var view *Static
	if base != nil {
		h.textMu.Lock()
		hasText := len(h.text) > 0
		h.textMu.Unlock()
		if hasText {
			view = base.Localized(h.translate)
		}
	}
	h.staticMu.Lock()
	h.staticView = view
	h.staticMu.Unlock()
}

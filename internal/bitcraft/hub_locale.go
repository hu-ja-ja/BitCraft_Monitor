package bitcraft

import "context"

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
		m := LoadGameText(ctx, h.api.HTTP, h.cacheDir, locale, h.log)
		if h.textSeq.Load() != seq {
			return
		}
		h.textMu.Lock()
		if h.textLocale == locale {
			h.text = m
		}
		h.textMu.Unlock()
		h.rebuildStatic()
	}()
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

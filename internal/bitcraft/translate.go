package bitcraft

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// GameLocales are the game-data languages BitCraft publishes. The codes are
// the file names of the game's localization CSVs, not BCP-47 tags: Japanese
// is "jp" there. English is the source text and has no file.
var GameLocales = []string{
	"en", "de", "es", "fr", "jp", "pl", "pt-BR", "ru", "zh-Hans", "zh-Hant",
}

// GameLocaleTag returns the BCP-47 tag for a game-data language code.
func GameLocaleTag(code string) string {
	if code == "jp" {
		return "ja"
	}
	return code
}

// ValidGameLocale reports whether code is a language BitCraft publishes.
func ValidGameLocale(code string) bool {
	for _, l := range GameLocales {
		if l == code {
			return true
		}
	}
	return false
}

const (
	gameTextBaseURL = "https://cdn.brico.app/I18N/"
	gameTextMaxAge  = 7 * 24 * time.Hour
	gameTextMaxSize = 8 << 20
)

// LoadGameText returns the game's source-string translations for locale. It
// uses the cached CSV while it is fresh, refreshes it otherwise, and falls
// back to the cached copy or English when the mirror is unreachable.
func LoadGameText(ctx context.Context, hc *http.Client, cacheDir, locale string, log *slog.Logger) map[string]string {
	if locale == "" || locale == "en" || !ValidGameLocale(locale) {
		return nil
	}
	path := filepath.Join(cacheDir, "game_text_"+locale+".csv")
	cached, cachedAt := readGameTextCache(path, log)
	if cached != nil && time.Since(cachedAt) < gameTextMaxAge {
		return cached
	}

	data, err := fetchGameText(ctx, hc, locale)
	if err != nil {
		if cached != nil {
			log.Warn("game text refresh failed, using cache", "locale", locale, "err", err)
			return cached
		}
		log.Warn("game text unavailable, using English", "locale", locale, "err", err)
		return nil
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		log.Warn("game text cache directory failed", "err", err)
	}
	if err := writeGameTextCache(path, data); err != nil {
		log.Warn("game text cache write failed", "err", err)
	}
	m, err := parseGameText(bytes.NewReader(data))
	if err != nil {
		log.Warn("game text parse failed, using English", "locale", locale, "err", err)
		return nil
	}
	log.Info("game text loaded", "locale", locale, "entries", len(m))
	return m
}

func fetchGameText(ctx context.Context, hc *http.Client, locale string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gameTextBaseURL+url.PathEscape(locale)+".csv", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", relay.UserAgent)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("game text: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, gameTextMaxSize))
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, fmt.Errorf("game text: empty response")
	}
	return b, nil
}

func readGameTextCache(path string, log *slog.Logger) (map[string]string, time.Time) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, time.Time{}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, time.Time{}
	}
	m, err := parseGameText(bytes.NewReader(b))
	if err != nil {
		log.Warn("game text cache unreadable", "path", path, "err", err)
		return nil, time.Time{}
	}
	return m, info.ModTime()
}

func writeGameTextCache(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// parseGameText reads the source,translation columns of a game CSV. The first
// occurrence of a source wins, as in the game's own lookup.
func parseGameText(r io.Reader) (map[string]string, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	m := make(map[string]string, len(rows))
	for i, row := range rows {
		if i == 0 || len(row) < 3 {
			continue
		}
		source, translation := row[1], row[2]
		if source == "" || translation == "" || strings.TrimSpace(source) == "" {
			continue
		}
		if _, ok := m[source]; !ok {
			m[source] = translation
		}
	}
	if len(m) == 0 {
		return nil, fmt.Errorf("game text: no translations")
	}
	return m, nil
}

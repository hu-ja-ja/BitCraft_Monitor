package bitcraft

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// FetchStatic downloads every desc part over short-lived WebSocket
// connections and returns the merged snapshot.
func FetchStatic(ctx context.Context, wsURL string, log *slog.Logger) (*Static, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	s := newStatic()
	for _, part := range staticParts {
		data, err := fetchStaticPart(ctx, wsURL, part)
		if err != nil {
			return nil, err
		}
		part.Merge(s, data)
		s.Parts[part.Name] = time.Now().UTC()
	}
	s.FetchedAt = time.Now().UTC()
	log.Info("static data fetched", "recipes", len(s.Recipes), "items", len(s.Items), "buildings", len(s.Buildings), "placeables", len(s.Placeables), "resources", len(s.Resources), "buffs", len(s.Buffs), "enemies", len(s.Enemies), "stats", len(s.StatNames), "constructions", len(s.Constructions), "terraforms", len(s.Terraforms))
	return s, nil
}

// fetchStaticPart downloads one group and rejects an empty result, so a
// broken subscription cannot overwrite a good cache with nothing.
func fetchStaticPart(ctx context.Context, wsURL string, part staticPart) (*Static, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	b, err := relay.FetchSnapshot(ctx, wsURL, part.Queries)
	if err != nil {
		return nil, err
	}
	s := ParseStatic(b)
	if !part.Has(s) {
		return nil, fmt.Errorf("static part %s: no rows", part.Name)
	}
	return s, nil
}

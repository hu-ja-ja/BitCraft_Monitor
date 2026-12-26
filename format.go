package main

import (
	"fmt"
	"strconv"
	"time"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/bitcraft"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

// regionCodeText is regionText without the region name: "R12".
func regionCodeText(region int) string {
	if region > 0 {
		return fmt.Sprintf("R%d", region)
	}
	return locales.RegionUnknown()
}

func regionText(region int, name string) string {
	if name != "" {
		return locales.RegionNameLabel(name, strconv.Itoa(region))
	}
	if region > 0 {
		return locales.RegionLabel(strconv.Itoa(region))
	}
	return locales.RegionUnknown()
}

func recipeName(st *bitcraft.Static, id int) string {
	if st != nil {
		if n := st.RecipeName(id); n != "" {
			return n
		}
	}
	return locales.RecipeFallback(strconv.Itoa(id))
}

func placeableName(st *bitcraft.Static, id int) string {
	if st != nil {
		if n := st.PlaceableName(id); n != "" {
			return n
		}
	}
	return locales.PlaceableFallback(strconv.Itoa(id))
}

func fmtNum(v float64) string {
	if v <= 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', 0, 64)
}

func shortDuration(d time.Duration) string {
	if d <= 0 {
		return "00:00"
	}
	sec := int(d.Round(time.Second).Seconds())
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

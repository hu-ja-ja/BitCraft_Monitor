package main

import (
	"embed"
	"path"

	"github.com/egoist/mygo/ui"
)

// The buff icons are Lucide icons, not the game's icon font. The game's icon
// field is kept as a rune and roughly mapped to a matching symbol.
//
//go:embed icons/buffs/*.svg
var buffIconFS embed.FS

var buffIconNames = map[rune]string{
	0x0001: "circle-question-mark", // placeholder
	0x0011: "biohazard",            // sickness
	0x0013: "package",              // box / carrying cargo
	0x0014: "brain",                // concussion
	0x0015: "shield",               // fire protection
	0x0016: "flame",                // fire / inner light
	0x0017: "shield",               // ice protection
	0x0018: "snowflake",            // ice / freezing
	0x0019: "sun",                  // light
	0x002A: "moon",                 // sleep
	0x0030: "cog",
	0x0031: "circle-question-mark", // talk
	0x0032: "package",              // supplies
	0x0034: "pickaxe",              // shovel
	0x0035: "wrench",
	0x0036: "axe", // scythe
	0x003B: "pickaxe",
	0x003D: "move",
	0x0043: "move",     // dodge
	0x0044: "crown",    // crown / empire
	0x0045: "arrow-up", // climb
	0x0046: "axe",
	0x005D: "gem",
	0x0060: "circle-question-mark", // claim
	0x0061: "shield",               // armor
	0x0062: "arrow-down",
	0x0065: "arrow-up",
	0x006D: "swords",
	0x0070: "zap",         // damage
	0x0074: "sparkles",    // teleport
	0x0078: "heart-pulse", // health
	0x0079: "arrow-up",
	0x007D: "zap",    // stamina
	0x007E: "swords", // weapon
	0x0084: "crosshair",
	0x008C: "utensils",      // small stomach
	0x00C8: "flask-conical", // elixir / potion
	0x00D5: "coins",         // hexcoin
	0x00E4: "sparkles",      // focus
	0x00E9: "sparkles",      // abstract / special
	0x010A: "utensils",      // fork / food
	0x0116: "fish",          // fishing
	0x0117: "fish",
	0x0118: "fish",
	0x0119: "droplets",    // fishing line
	0x011A: "swords",      // heavy swings
	0x011B: "axe",         // hewing
	0x011C: "arrow-up",    // pull up
	0xFF60: "gem",         // hexite
	0xFF7D: "shield",      // shield bash
	0xFF7F: "swords",      // shortsword
	0xFF84: "target",      // expose weakness
	0xFFB7: "heart-pulse", // empire gift
	0xFFB8: "hammer",      // bludgeon
	0xFFC6: "swords",      // swing
	0xFFD5: "sailboat",    // boat
	0xFFDA: "footprints",  // shoes
	0xFFE5: "hammer",      // carpentry
	0xFFE8: "fish",        // fishing
	0xFFE9: "leaf",        // foraging
	0xFFEB: "crosshair",   // hunting
	0xFFEC: "shirt",       // leatherworking
	0xFFEE: "book-open",   // scholar
	0xFFEF: "hammer",      // smithing
	0xFFF0: "shirt",       // tailoring
}

var buffIcons = loadBuffIcons()

func loadBuffIcons() map[string]*ui.SVG {
	entries, err := buffIconFS.ReadDir("icons/buffs")
	if err != nil {
		panic(err)
	}
	icons := make(map[string]*ui.SVG, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		b, err := buffIconFS.ReadFile(path.Join("icons/buffs", entry.Name()))
		if err != nil {
			panic(err)
		}
		icons[entry.Name()[:len(entry.Name())-len(".svg")]] = ui.MustParseSVG(b)
	}
	if icons["circle-question-mark"] == nil {
		panic("buff icon fallback missing")
	}
	return icons
}

func buffIcon(code rune) *ui.SVG {
	name, ok := buffIconNames[code]
	if !ok {
		name = "circle-question-mark"
	}
	if icon := buffIcons[name]; icon != nil {
		return icon
	}
	return buffIcons["circle-question-mark"]
}

package bitcraft

import (
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/hu-ja-ja/BitCraft_Monitor/internal/relay"
)

// BuffRef identifies one buff filter entry and the category it belongs to.
type BuffRef struct {
	ID       int
	Family   string
	Category BuffCategory
}

func (r BuffRef) group() BuffCategory {
	if r.Category == "" {
		return BuffCategoryOther
	}
	return r.Category
}

// Key is the stable filter key stored in the configuration. Grouped buff
// variants share one family key.
func (r BuffRef) Key() string {
	if r.Family != "" {
		return r.Family
	}
	return "buff:" + strconv.Itoa(r.ID)
}

// GroupKey silences or alerts every buff in the category.
func (r BuffRef) GroupKey() string { return "category:" + string(r.group()) }

// BuffSource is the broad origin of a buff's effect.
type BuffSource string

const (
	BuffSourceFood        BuffSource = "food"
	BuffSourcePotion      BuffSource = "potion"
	BuffSourceElixir      BuffSource = "elixir"
	BuffSourceCharm       BuffSource = "charm"
	BuffSourceEquipment   BuffSource = "equipment"
	BuffSourceInstrument  BuffSource = "instrument"
	BuffSourceWork        BuffSource = "work"
	BuffSourceCombat      BuffSource = "combat"
	BuffSourceDebuff      BuffSource = "debuff"
	BuffSourceEnvironment BuffSource = "environment"
	BuffSourceSettlement  BuffSource = "settlement"
	BuffSourceEmpire      BuffSource = "empire"
	BuffSourceContract    BuffSource = "contract"
	BuffSourceEvent       BuffSource = "event"
	BuffSourceAction      BuffSource = "action"
	BuffSourceItem        BuffSource = "item"
	BuffSourceOther       BuffSource = "other"
)

// BuffItem is one row of the buff notification filter. Aliases holds the
// localized names of every folded variant so search still finds a family by
// any of its members.
type BuffItem struct {
	Ref        BuffRef
	Name       string
	Aliases    []string
	Icon       rune
	Beneficial bool
	Source     BuffSource
	RepName    string
	Stats      []ActiveBuffStat
	Origins    []BuffOrigin
}

// Key is the item's stable filter key.
func (it BuffItem) Key() string { return it.Ref.Key() }

// Group is the category the item belongs to in the filter list.
func (it BuffItem) Group() string { return string(it.Ref.group()) }

// GroupKey is the category's filter key.
func (it BuffItem) GroupKey() string { return it.Ref.GroupKey() }

var buffTierPrefixes = []string{
	"High Quality ", "Basic ", "Simple ", "Rough ", "Sturdy ", "Fine ", "Exquisite ",
	"Infused ", "Magnificent ", "Ornate ", "Peerless ", "Pristine ", "Flawless ",
}

var buffRomanSuffixes = map[string]bool{
	"I": true, "II": true, "III": true, "IV": true, "V": true,
	"VI": true, "VII": true, "VIII": true, "IX": true, "X": true,
}

func isBuffRomanSuffix(tok string) bool { return buffRomanSuffixes[tok] }

func isBuffTSuffix(tok string) bool {
	if len(tok) < 2 || tok[0] != 'T' {
		return false
	}
	for i := 1; i < len(tok); i++ {
		if tok[i] < '0' || tok[i] > '9' {
			return false
		}
	}
	return true
}

// stripBuffVariantSuffix removes trailing variant markers such as " II",
// " T5" and " (III)" that differ only between redundant buff variants.
func stripBuffVariantSuffix(name string) string {
	name = strings.TrimSpace(name)
	if strings.HasSuffix(name, ")") {
		if i := strings.LastIndex(name, " ("); i > 0 {
			if isBuffRomanSuffix(name[i+2 : len(name)-1]) {
				return strings.TrimSpace(name[:i])
			}
		}
	}
	if i := strings.LastIndexByte(name, ' '); i > 0 {
		tok := name[i+1:]
		if isBuffRomanSuffix(tok) || isBuffTSuffix(tok) {
			return strings.TrimSpace(name[:i])
		}
	}
	return name
}

// buffBaseName folds level, tier and trailing numeral variants into the
// family's source name.
func buffBaseName(raw string) (base string, hasLevel, hasTier bool) {
	name := strings.TrimSpace(raw)
	if rest, ok := strings.CutPrefix(name, "Level "); ok {
		i := 0
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		if i > 0 && i < len(rest) && rest[i] == ' ' {
			name = strings.TrimSpace(rest[i+1:])
			hasLevel = true
		}
	}
	if rest, ok := strings.CutPrefix(name, "Deluxe "); ok {
		name = rest
	}
	for _, prefix := range buffTierPrefixes {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			name = rest
			hasTier = true
			break
		}
	}
	name = stripBuffVariantSuffix(name)
	switch {
	case strings.HasSuffix(name, " Pie"):
		name = "Pie"
	case strings.HasSuffix(name, " Popsicle"):
		name = "Popsicle"
	case strings.HasSuffix(name, " Uggo"):
		name = "Uggo"
	case strings.HasPrefix(name, "Enormous ") && strings.HasSuffix(name, " Inspiration"):
		name = "Enormous Inspiration"
	case strings.HasPrefix(name, "Rumbagh's ") && strings.HasSuffix(name, " Contract"):
		name = "Rumbagh's Contracts"
	case strings.HasPrefix(name, "Emperor's Gift of "):
		name = "Emperor's Gift"
	case strings.HasPrefix(name, "Ancient ") && strings.HasSuffix(name, " Inspiration"):
		name = "Ancient Knowledge"
	case strings.HasSuffix(name, " Energy"):
		name = "Energy"
	case name == "Crushed Armor" || name == "Cracked Armor" || name == "Smash Armor" ||
		name == "Exposed Weakness" || name == "Debilitating Strike":
		name = "Armor Reduction"
	case name == "Bleed" || name == "Poisoned" || name == "Grievous Wound" ||
		name == "Deep Bite" || name == "Open Wound" || name == "Limb Slash":
		name = "Wounds"
	case name == "AccuracyDown" || name == "Leg Shot" || name == "Crab Blind" ||
		name == "Webbed" || name == "MovementSpeedDown":
		name = "Impairments"
	}
	return name, hasLevel, hasTier
}

// buffFamilyBase folds buff types that describe one shared filter family.
func buffFamilyBase(b Buff) (base string, hasLevel, hasTier bool) {
	base, hasLevel, hasTier = buffBaseName(rawBuffName(b))
	switch {
	case b.BuffType == "Teas":
		base = "Teas"
	case b.BuffType == "Wonder Buffs":
		base = "Wonder Buffs"
	case b.BuffType == "Arrows":
		base = "Arrows"
	case strings.Contains(b.BuffType, "Charm"):
		base = "Charms"
	case strings.Contains(b.BuffType, "Instrument"):
		base = "Instruments"
	case strings.Contains(b.BuffType, "Rez Sickness"):
		base = "Rez Sickness"
	case b.BuffType == "Combat Armor Bonus" || b.BuffType == "Combat Armor Bonus, Slow" ||
		b.BuffType == "Shield Block" || b.BuffType == "Crab Armor Up":
		base = "Defense Buffs"
	case b.BuffType == "Smithing Damage Buff":
		base = "Smithing Damage"
	}
	return base, hasLevel, hasTier
}

// standaloneBuffFamilies are family labels that are complete on their own even
// when the game text has no separate translation for the base string.
var standaloneBuffFamilies = map[string]bool{
	"Pie": true, "Popsicle": true, "Uggo": true,
	"Enormous Inspiration": true, "Rumbagh's Contracts": true,
	"Emperor's Gift": true, "Ancient Knowledge": true, "Energy": true,
	"Teas": true, "Wonder Buffs": true, "Arrows": true,
	"Charms": true, "Instruments": true, "Rez Sickness": true,
	"Defense Buffs": true, "Smithing Damage": true,
	"Armor Reduction": true, "Wounds": true, "Impairments": true,
}

func buffSlug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(unicode.ToLower(r))
			dash = false
			continue
		}
		dash = true
	}
	return b.String()
}

func normalizeBuffCategory(cat BuffCategory) BuffCategory {
	for _, c := range BuffCategories {
		if c == cat {
			return c
		}
	}
	return BuffCategoryOther
}

func buffCategoryOf(b Buff) BuffCategory {
	if b.Category != "" {
		return normalizeBuffCategory(b.Category)
	}
	return normalizeBuffCategory(ClassifyBuff(b.Name, b.BuffType, b.Beneficial))
}

func rawBuffName(b Buff) string {
	if b.RawName != "" {
		return b.RawName
	}
	return b.Name
}

// buffFamilyKey is the stable filter key shared by redundant variants.
func buffFamilyKey(id int, b Buff) string {
	base, _, _ := buffFamilyBase(b)
	slug := buffSlug(base)
	if slug == "" {
		return "buff:" + strconv.Itoa(id)
	}
	return "buff:" + string(buffCategoryOf(b)) + ":" + slug
}

// buffFamilyOrder lists the filter rows in a deliberate gameplay order per
// category. Unlisted families fall back to name order after the listed ones.
var buffFamilyOrder = map[BuffCategory][]string{
	BuffCategoryFood: {
		"Pie",
		"Action Speed", "Construction Speed", "Combat Cooldown", "Movement Speed",
		"Active Stamina Regeneration", "Food Regen",
		"Cart Speed", "Mount Speed", "Sailing Speed",
		"Tree Food Stash", "Teas", "Wonder Buffs", "Popsicle",
		"Skitch's Strength", "Sushi Fishing",
	},
	BuffCategoryPotion: {
		"Healing Potion", "Stamina Potion", "Antidote",
	},
	BuffCategoryElixir: {
		"Building Speed Elixir", "Crafting Speed Elixir", "Gathering Speed Elixir",
		"Fishing Elixir", "Reckless Foraging Power",
		"Berserker's Crafting Elixir", "Berserker's Gathering Elixir",
	},
	BuffCategoryWork: {
		"Quarrystone Mining", "Reel In", "Let It Run", "Heavy Swings", "Tree of Wisdom",
		"Ancient Knowledge", "Instruments", "Charms",
		"Fishy Motivation", "Lost Construction Power",
	},
	BuffCategoryCombat: {
		"Combat Strength", "Sword Flurry",
		"Defense Buffs",
		"Berserk", "Reckless Rage", "Sniper's Stance",
		"Arrows",
		"Smithing Damage", "Hewing Strikes",
		"Defenseless", "Breaking the Roots",
	},
	BuffCategoryDebuff: {
		"Armor Reduction", "Wounds", "Impairments",
		"It's Getting Away", "Snapping The Line",
		"Grasping Roots", "Reckless Poison",
		"Starving", "Freezing", "Overheating", "Darkness", "Dazed",
		"Rez Sickness",
		"Friend Warp Sickness", "Teleportation Sickness", "Recently Used Elevator",
		"Carrying Cargo", "Ground Slam Daze", "Umbura's Fury", "Energy",
	},
	BuffCategoryOther: {
		"Winter's Light", "Emperor's Gift", "Uggo",
		"Enormous Inspiration", "Rumbagh's Contracts",
		"Mythic Fish Motivation", "Terror of the Seas",
		"Futuremaker's Haste", "Happy Holidays",
		"Inner Light", "Nearby Flame", "Sprint", "Figurine of the Sea",
	},
}

func buffFamilyRank(cat BuffCategory, base string) int {
	for i, name := range buffFamilyOrder[cat] {
		if name == base {
			return i
		}
	}
	return len(buffFamilyOrder[cat])
}

type buffMember struct {
	id   int
	buff Buff
}

var buffTierRanks = map[string]int{
	"Basic": 1, "Rough": 1,
	"Simple":  2,
	"Infused": 3, "Sturdy": 3,
	"Fine":         4,
	"Exquisite":    5,
	"Peerless":     6,
	"Ornate":       7,
	"Pristine":     8,
	"Magnificent":  9,
	"Flawless":     10,
	"High Quality": 11,
}

var buffRomanValues = map[string]int{
	"I": 1, "II": 2, "III": 3, "IV": 4, "V": 5,
	"VI": 6, "VII": 7, "VIII": 8, "IX": 9, "X": 10,
}

var buffUggoRanks = map[string]int{
	"Commonly": 1, "Uncommonly": 2, "Rarely": 3,
	"Epicly": 4, "Legendarily": 5, "Mythicly": 6,
}

func buffSuffixRank(name string) int {
	name = strings.TrimSpace(name)
	if strings.HasSuffix(name, ")") {
		if i := strings.LastIndex(name, " ("); i > 0 {
			if rank := buffRomanValues[name[i+2:len(name)-1]]; rank > 0 {
				return rank
			}
		}
	}
	if i := strings.LastIndexByte(name, ' '); i > 0 {
		tok := name[i+1:]
		if rank := buffRomanValues[tok]; rank > 0 {
			return rank
		}
		if isBuffTSuffix(tok) {
			if n, err := strconv.Atoi(tok[1:]); err == nil {
				return n
			}
		}
	}
	return 0
}

// buffVariantTag extracts the progression attributes used to pick the lowest
// tier representative of a folded family.
func buffVariantTag(raw string) (level, deluxe, tier, suffix, special int) {
	name := strings.TrimSpace(raw)
	if rest, ok := strings.CutPrefix(name, "Level "); ok {
		i := 0
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		if i > 0 && i < len(rest) && rest[i] == ' ' {
			level, _ = strconv.Atoi(rest[:i])
			name = strings.TrimSpace(rest[i+1:])
		}
	}
	if rest, ok := strings.CutPrefix(name, "Deluxe "); ok {
		deluxe = 1
		name = rest
	}
	for _, prefix := range buffTierPrefixes {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			tier = buffTierRanks[strings.TrimSuffix(prefix, " ")]
			name = rest
			break
		}
	}
	suffix = buffSuffixRank(name)
	if strings.HasSuffix(name, " Uggo") {
		special = buffUggoRanks[strings.TrimSuffix(name, " Uggo")]
	}
	return level, deluxe, tier, suffix, special
}

func buffRepresentativeLess(a, b buffMember) bool {
	al, ad, at, as, ax := buffVariantTag(rawBuffName(a.buff))
	bl, bd, bt, bs, bx := buffVariantTag(rawBuffName(b.buff))
	if al != bl {
		return al < bl
	}
	if ad != bd {
		return ad < bd
	}
	if at != bt {
		return at < bt
	}
	if as != bs {
		return as < bs
	}
	if ax != bx {
		return ax < bx
	}
	ar, br := strings.ToLower(rawBuffName(a.buff)), strings.ToLower(rawBuffName(b.buff))
	if ar != br {
		return ar < br
	}
	return a.id < b.id
}

func chooseBuffRepresentative(members []buffMember) buffMember {
	best := members[0]
	for _, m := range members[1:] {
		if buffRepresentativeLess(m, best) {
			best = m
		}
	}
	return best
}

func stripLocalizedLevelPrefix(s string) string {
	runes := []rune(s)
	for i, r := range runes {
		if !unicode.IsDigit(r) {
			continue
		}
		j := i
		for j < len(runes) && unicode.IsDigit(runes[j]) {
			j++
		}
		for j < len(runes) && unicode.IsSpace(runes[j]) {
			j++
		}
		if j < len(runes) {
			return strings.TrimSpace(string(runes[j:]))
		}
		break
	}
	return s
}

func (s *Static) buffFamilyDisplayName(key string, rep buffMember) string {
	if s != nil && s.BuffGroupNames != nil {
		if name := s.BuffGroupNames[key]; name != "" {
			return name
		}
	}
	raw := rawBuffName(rep.buff)
	base, hasLevel, hasTier := buffFamilyBase(rep.buff)
	if rep.buff.Name == raw || standaloneBuffFamilies[base] {
		return base
	}
	name := stripBuffVariantSuffix(rep.buff.Name)
	if hasLevel {
		name = stripLocalizedLevelPrefix(name)
	}
	if hasTier {
		if _, after, ok := strings.Cut(name, "の"); ok && strings.TrimSpace(after) != "" {
			name = strings.TrimSpace(after)
		} else if i := strings.IndexByte(name, ' '); i > 0 {
			name = strings.TrimSpace(name[i+1:])
		}
	}
	if name == "" {
		return base
	}
	return name
}

// buffSourceOf classifies a buff family into the broad kind of gameplay
// source that grants it for the filter tooltip.
func buffSourceOf(base string, b Buff) BuffSource {
	switch b.Category {
	case BuffCategoryFood:
		return BuffSourceFood
	case BuffCategoryPotion:
		return BuffSourcePotion
	case BuffCategoryElixir:
		return BuffSourceElixir
	case BuffCategoryWork:
		switch base {
		case "Charms":
			return BuffSourceCharm
		case "Instruments":
			return BuffSourceInstrument
		}
		return BuffSourceWork
	case BuffCategoryCombat:
		return BuffSourceCombat
	case BuffCategoryDebuff:
		if strings.Contains(b.BuffType, "TrinketBuffProc") {
			return BuffSourceEquipment
		}
		switch base {
		case "Starving", "Freezing", "Overheating", "Darkness", "Dazed",
			"Rez Sickness", "Friend Warp Sickness", "Teleportation Sickness",
			"Recently Used Elevator":
			return BuffSourceEnvironment
		case "Carrying Cargo":
			return BuffSourceItem
		}
		return BuffSourceDebuff
	case BuffCategoryOther:
		switch {
		case b.BuffType == "Settlement Buff":
			return BuffSourceSettlement
		case b.BuffType == "Empire Buff":
			return BuffSourceEmpire
		case strings.HasPrefix(b.BuffType, "Rumbagh's "):
			return BuffSourceContract
		case base == "Winter's Light" || base == "Happy Holidays":
			return BuffSourceEvent
		case base == "Inner Light" || base == "Nearby Flame":
			return BuffSourceEnvironment
		case base == "Sprint":
			return BuffSourceAction
		case base == "Figurine of the Sea":
			return BuffSourceItem
		}
		return BuffSourceOther
	}
	return BuffSourceOther
}

func (s *Static) buffItemStats(b Buff) []ActiveBuffStat {
	if len(b.Stats) == 0 {
		return nil
	}
	out := make([]ActiveBuffStat, 0, len(b.Stats))
	for _, stat := range b.Stats {
		name := s.StatName(stat.Type)
		if name == "" {
			continue
		}
		out = append(out, ActiveBuffStat{Name: name, Value: stat.Value, Percent: stat.Percent})
	}
	return out
}

func buffOriginKindRank(kind BuffOriginKind) int {
	switch kind {
	case BuffOriginFood:
		return 0
	case BuffOriginEquipment:
		return 1
	case BuffOriginBuilding:
		return 2
	case BuffOriginItem:
		return 3
	case BuffOriginAction:
		return 4
	case BuffOriginAbility:
		return 5
	case BuffOriginEnvironment:
		return 6
	default:
		return 7
	}
}

// eventRegionFoodIDs and eventRegionBuildingIDs are foods and facilities from
// the Uncharted Islands limited-time region (summer 2026) that are no longer in
// the live world. Wonder Fruits (Maker's Tree) and Popsicle (Packed Ice) became
// permanent content, so they are intentionally not listed.
var eventRegionFoodIDs = map[int]bool{
	1111346048: true, // Tropical Curry
	496454053:  true, // Tropical Sushi
	142467609:  true, // Omurice
	656643169:  true, // Seaweed Salad
	2042059344: true, // Cooked Crab Meat
	1849593214: true, // Crab Rolls
	350279654:  true, // Piña Colada
}

var eventRegionBuildingIDs = map[int]bool{
	1878791333: true, // Fihs Display
	327695539:  true, // Giant Paranensis Display
	1117272179: true, // Uggo, Terror of the Seas
	322382044:  true, // Hourglass of the Futuremakers
}

func isEventRegionOrigin(o BuffOrigin) bool {
	switch o.Kind {
	case BuffOriginFood:
		return eventRegionFoodIDs[o.ID]
	case BuffOriginBuilding:
		return eventRegionBuildingIDs[o.ID]
	}
	return false
}

// buffRetiredByEventRegionOrigin reports whether every known origin of a buff
// is a retired event-region food or facility.
func (s *Static) buffRetiredByEventRegionOrigin(id int) bool {
	list := s.BuffOrigins[id]
	if len(list) == 0 {
		return false
	}
	for _, o := range list {
		if !isEventRegionOrigin(o) {
			return false
		}
	}
	return true
}

// buffItemOrigins resolves and deduplicates one representative buff's sources.
func (s *Static) buffItemOrigins(id int) []BuffOrigin {
	list := s.BuffOrigins[id]
	if len(list) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := make([]BuffOrigin, 0, len(list))
	for _, o := range list {
		if isEventRegionOrigin(o) {
			continue
		}
		name := o.Name
		switch o.Kind {
		case BuffOriginFood, BuffOriginEquipment:
			name = s.Items[o.ID]
			if name == "" {
				name = s.Cargo[o.ID]
			}
		case BuffOriginBuilding:
			name = s.Buildings[o.ID]
		}
		if name == "" {
			continue
		}
		o.Name = name
		key := string(o.Kind) + "|" + name + "|" + strconv.FormatFloat(o.Chance, 'g', -1, 64)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, o)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := buffOriginKindRank(out[i].Kind), buffOriginKindRank(out[j].Kind)
		if ri != rj {
			return ri < rj
		}
		ai, aj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if ai != aj {
			return ai < aj
		}
		return out[i].Chance < out[j].Chance
	})
	return out
}

// BuffItems returns one filter row per buff family, folding redundant level,
// tier and numbered variants together in a deliberate order.
func (s *Static) BuffItems() []BuffItem {
	if s == nil {
		return nil
	}
	groups := map[string][]buffMember{}
	for id, b := range s.Buffs {
		if b.Name == "" || s.buffRetiredByEventRegionOrigin(id) {
			continue
		}
		b.Category = buffCategoryOf(b)
		key := buffFamilyKey(id, b)
		groups[key] = append(groups[key], buffMember{id: id, buff: b})
	}
	rank := make(map[BuffCategory]int, len(BuffCategories))
	for i, c := range BuffCategories {
		rank[c] = i
	}
	type ordered struct {
		item       BuffItem
		catRank    int
		familyRank int
		base       string
	}
	rows := make([]ordered, 0, len(groups))
	for key, members := range groups {
		rep := chooseBuffRepresentative(members)
		base, _, _ := buffFamilyBase(rep.buff)
		cat := rep.buff.Category
		aliasSet := map[string]bool{}
		var aliases []string
		for _, m := range members {
			for _, name := range []string{m.buff.Name, rawBuffName(m.buff)} {
				if name != "" && !aliasSet[name] {
					aliasSet[name] = true
					aliases = append(aliases, name)
				}
			}
		}
		sort.Strings(aliases)
		rows = append(rows, ordered{
			item: BuffItem{
				Ref:        BuffRef{ID: rep.id, Family: key, Category: cat},
				Name:       s.buffFamilyDisplayName(key, rep),
				Aliases:    aliases,
				Icon:       rep.buff.Icon,
				Beneficial: rep.buff.Beneficial,
				Source:     buffSourceOf(base, rep.buff),
				RepName:    rep.buff.Name,
				Stats:      s.buffItemStats(rep.buff),
				Origins:    s.buffItemOrigins(rep.id),
			},
			catRank:    rank[cat],
			familyRank: buffFamilyRank(cat, base),
			base:       base,
		})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].catRank != rows[j].catRank {
			return rows[i].catRank < rows[j].catRank
		}
		if rows[i].familyRank != rows[j].familyRank {
			return rows[i].familyRank < rows[j].familyRank
		}
		ai, aj := strings.ToLower(rows[i].item.Name), strings.ToLower(rows[j].item.Name)
		if ai != aj {
			return ai < aj
		}
		if rows[i].base != rows[j].base {
			return rows[i].base < rows[j].base
		}
		return rows[i].item.Key() < rows[j].item.Key()
	})
	items := make([]BuffItem, len(rows))
	for i := range rows {
		items[i] = rows[i].item
	}
	return items
}

// buffGroupNames translates each buff family's base name for the localized
// static view when the game text has that base string.
func (s *Static) buffGroupNames(tr func(string) string) map[string]string {
	if s == nil || tr == nil || len(s.Buffs) == 0 {
		return nil
	}
	out := map[string]string{}
	for id, b := range s.Buffs {
		if b.Name == "" {
			continue
		}
		key := buffFamilyKey(id, b)
		if _, ok := out[key]; ok {
			continue
		}
		base, _, _ := buffFamilyBase(b)
		if translated := tr(base); translated != "" && (translated != base || standaloneBuffFamilies[base]) {
			out[key] = translated
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// cargoBuffID is Carrying Cargo, BitCraft's badge while a heavy load slows
// the player: its only effect reads as Movement Multiplier 0%.
const cargoBuffID = 11

// activeBuffs reads the account's active buffs and drops expired rows. The
// server keeps every buff ever seen, with a zero start timestamp once it ends.
func activeBuffs(st *Store, static *Static, id uint64, now time.Time) []ActiveBuff {
	row, ok := st.Row("active_buff_state", id)
	if !ok {
		return nil
	}
	list, ok := row["active_buffs"].([]any)
	if !ok {
		return nil
	}
	buffs := make([]ActiveBuff, 0, len(list))
	for _, raw := range list {
		fields, ok := raw.([]any)
		if !ok || len(fields) < 3 {
			continue
		}
		buffID, ok := relay.ToInt(fields[0])
		if !ok {
			continue
		}
		// Carrying Cargo only says Movement Multiplier 0%: a badge with
		// nothing under it, so it stays out of the list.
		if buffID == cargoBuffID {
			continue
		}
		start, ok := buffTimestamp(fields[1])
		if !ok || start <= 0 {
			continue
		}
		duration, ok := relay.ToInt(fields[2])
		if !ok {
			continue
		}
		desc, ok := static.Buff(buffID)
		if !ok || desc.Name == "" {
			continue
		}
		var values []float64
		if len(fields) > 3 {
			if arr, ok := fields[3].([]any); ok {
				values = make([]float64, 0, len(arr))
				for _, raw := range arr {
					if v, ok := relay.ToFloat64(raw); ok {
						values = append(values, v)
					}
				}
			}
		}
		category := desc.Category
		if category == "" {
			category = ClassifyBuff(desc.Name, desc.BuffType, desc.Beneficial)
		}
		b := ActiveBuff{ID: buffID, Name: desc.Name, Category: category, Family: buffFamilyKey(buffID, desc), Icon: desc.Icon, Beneficial: desc.Beneficial}
		for i, stat := range desc.Stats {
			value := stat.Value
			if i < len(values) {
				value = values[i]
			}
			name := static.StatName(stat.Type)
			if name == "" {
				continue
			}
			b.Stats = append(b.Stats, ActiveBuffStat{Name: name, Value: value, Percent: stat.Percent})
		}
		if duration < 0 {
			b.Persistent = true
		} else {
			end := time.Unix(start, 0).Add(time.Duration(duration) * time.Second)
			if !now.Before(end) {
				continue
			}
			b.Remaining = end.Sub(now)
		}
		buffs = append(buffs, b)
	}
	sort.SliceStable(buffs, func(i, j int) bool {
		a, b := buffs[i], buffs[j]
		if a.Beneficial != b.Beneficial {
			return a.Beneficial
		}
		if a.Persistent != b.Persistent {
			return !a.Persistent
		}
		if a.Remaining != b.Remaining {
			return a.Remaining < b.Remaining
		}
		return a.Name < b.Name
	})
	return buffs
}

// buffTimestamp reads OnlineTimestamp's integer seconds.
func buffTimestamp(v any) (int64, bool) {
	switch x := v.(type) {
	case []any:
		if len(x) > 0 {
			n, ok := relay.ToInt(x[0])
			return int64(n), ok
		}
	case map[string]any:
		n, ok := relay.ToInt(x["value"])
		return int64(n), ok
	}
	n, ok := relay.ToInt(v)
	return int64(n), ok
}

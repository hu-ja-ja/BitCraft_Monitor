package bitcraft

// Localized returns a copy whose player-facing names are translated. Recipe
// templates and their item names are translated separately, so RecipeName
// still fills the translated template.
func (s *Static) Localized(tr func(string) string) *Static {
	if s == nil || tr == nil {
		return s
	}
	out := *s
	out.cache = &staticCache{}
	if s.SpawnGroupLabels != nil || s.SpawnPlaceables != nil {
		out.SpawnGroupLabels = s.localizedSpawnLabels(tr)
	}
	if s.Recipes != nil {
		out.Recipes = make(map[int]Recipe, len(s.Recipes))
		for id, r := range s.Recipes {
			r.Name = tr(r.Name)
			out.Recipes[id] = r
		}
	}
	if s.Items != nil {
		out.Items = make(map[int]string, len(s.Items))
		for id, name := range s.Items {
			out.Items[id] = tr(name)
		}
	}
	if s.Cargo != nil {
		out.Cargo = make(map[int]string, len(s.Cargo))
		for id, name := range s.Cargo {
			out.Cargo[id] = tr(name)
		}
	}
	if s.Buildings != nil {
		out.Buildings = make(map[int]string, len(s.Buildings))
		for id, name := range s.Buildings {
			out.Buildings[id] = tr(name)
		}
	}
	if s.Placeables != nil {
		out.Placeables = make(map[int]string, len(s.Placeables))
		for id, name := range s.Placeables {
			out.Placeables[id] = tr(name)
		}
	}
	if s.PlaceableTags != nil {
		out.PlaceableGroupLabels = make(map[string]string, len(s.PlaceableTags))
		for _, tag := range s.PlaceableTags {
			out.PlaceableGroupLabels[tag] = tr(tag)
		}
	}
	if s.Resources != nil {
		out.Resources = make(map[int]Resource, len(s.Resources))
		for id, r := range s.Resources {
			r.Name = tr(r.Name)
			out.Resources[id] = r
		}
	}
	if s.Buffs != nil {
		out.Buffs = make(map[int]Buff, len(s.Buffs))
		for id, b := range s.Buffs {
			b.Name = tr(b.Name)
			out.Buffs[id] = b
		}
		out.BuffGroupNames = s.buffGroupNames(tr)
	}
	if s.BuffOrigins != nil {
		out.BuffOrigins = make(map[int][]BuffOrigin, len(s.BuffOrigins))
		for id, list := range s.BuffOrigins {
			cp := make([]BuffOrigin, len(list))
			for i, o := range list {
				if o.Name != "" {
					o.Name = tr(o.Name)
				}
				cp[i] = o
			}
			out.BuffOrigins[id] = cp
		}
	}
	if s.StatNames != nil {
		out.StatNames = make(map[int]string, len(s.StatNames))
		for id, name := range s.StatNames {
			out.StatNames[id] = tr(name)
		}
	}
	if s.Constructions != nil {
		out.Constructions = make(map[int]Construction, len(s.Constructions))
		for id, c := range s.Constructions {
			c.Name = tr(c.Name)
			out.Constructions[id] = c
		}
	}
	return &out
}

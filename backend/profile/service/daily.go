package service

import (
	"slices"
)

// Preserve the identifiers accepted by pre-Daily clients. A read never rewrites
// a member's saved order. Favorite and unfavorite work across both generations.
func (p Preferences) DailyView(modern bool) Preferences {
	adapt := func(k string) string {
		if modern && (k == "mind" || k == "health") {
			return "daily"
		}
		if !modern && k == "daily" {
			return "health"
		}
		return k
	}
	group := func(keys []string) []string {
		out := []string{}
		for _, k := range keys {
			x := adapt(k)
			if !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
		return out
	}
	p.Favorites = group(p.Favorites)
	p.AppOrder = group(p.AppOrder)
	p.DefaultApp = adapt(p.DefaultApp)
	return p
}

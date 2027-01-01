package service

import (
	"lifeos/backend/routing"
	"slices"
)

func (p Preferences) WorkspaceView() Preferences {
	merge := func(list []string) []string {
		out := make([]string, 0, len(list))
		for _, item := range list {
			id := routing.WorkspaceID(item)
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		return out
	}
	p.Favorites = merge(p.Favorites)
	p.AppOrder = merge(p.AppOrder)
	return p
}

// Translate launch destinations only. Access policies remain attached to the
// original resource even when it has moved under a different app.
func (p Preferences) CurrentApps() Preferences {
	target := func(id string) string {
		switch id {
		case "books", "newsroom", "notes", "chess":
			return "home"
		case "mind":
			return "health"
		}
		return routing.WorkspaceID(id)
	}
	merge := func(ids []string) []string {
		out := make([]string, 0, len(ids))
		for _, id := range ids {
			if next := target(id); next != "home" && !slices.Contains(out, next) {
				out = append(out, next)
			}
		}
		return out
	}
	p.AppOrder, p.Favorites, p.DefaultApp = merge(p.AppOrder), merge(p.Favorites), target(p.DefaultApp)
	return p
}

func (p *Preferences) RemoveRetiredApps() {
	retired := func(id string) bool { return id == "books" || id == "newsroom" || id == "notes" || id == "chess" }
	p.AppOrder = slices.DeleteFunc(p.AppOrder, retired)
	p.Favorites = slices.DeleteFunc(p.Favorites, retired)
	if retired(p.DefaultApp) {
		p.DefaultApp = "home"
	}
	for _, app := range []string{"books", "newsroom", "notes", "chess"} {
		delete(p.AppAccents, app)
		delete(p.AppThemes, app)
	}
}

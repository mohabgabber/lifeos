package main

import "slices"

// Merge only navigation. The names of the underlying resources, their policies,
// PINs, media and user-owned records must remain independent.
func workspaceID(id string) string {
	switch id {
	case "atlas":
		return "hobbies"
	case "research":
		return "learning"
	case "mesh":
		return "shield"
	default:
		return id
	}
}

func (p preferences) workspaceView() preferences {
	merge := func(list []string) []string {
		out := make([]string, 0, len(list))
		for _, item := range list {
			id := workspaceID(item)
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
func (p preferences) currentApps() preferences {
	target := func(id string) string {
		switch id {
		case "books", "newsroom", "notes", "chess":
			return "home"
		case "mind":
			return "health"
		}
		return workspaceID(id)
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

func (p *preferences) removeRetiredApps() {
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

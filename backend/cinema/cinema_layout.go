package cinema

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	cinemamodel "lifeos/backend/cinema/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	"slices"
	"strconv"
	"strings"
	"time"
)

func PutLayout(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, in CinemaInput) (any, error) {
	if a.Restricted || a.Age < 18 {
		return nil, platform.Forbidden
	}
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951083)"); err != nil {
		return nil, err
	}
	l, e := cinemamodel.ReadLayout(ctx, tx, a)
	if e != nil {
		return nil, e
	}
	changed := platform.Problem{Code: 409, Text: "Your library changed. Reopen the collection to update it."}
	if in.Version != l.Revision {
		return nil, changed
	}
	id := in.Shelf.ID
	refresh := []string{}
	if in.Operation == "share" || in.Collection.CoverPhoto != nil {
		l.Previous, l.UndoUntil = nil, 0
	} else if in.Operation == "edit" || in.Operation == "create" || in.Operation == "reset" {
		if e = l.RememberGroups(time.Now()); e != nil {
			return nil, e
		}
	}
	if !a.Hidden() && id != "" && (in.Operation == "edit" || in.Operation == "reset") {
		if old := cinemamodel.PickShelf(l.Groups, id); old != nil && !old.Household {
			if e = platform.SaveVersion(ctx, tx, a.ID, "cinema", id, "collection", l.Revision, *old, in.Operation == "reset"); e != nil {
				return nil, e
			}
		}
	}
	switch in.Operation {
	case "undo":
		if !in.Confirm {
			return nil, platform.Bad("Confirm previous grouping")
		}
		if err := l.UndoGroups(time.Now()); err != nil {
			return nil, err
		}
	case "options":
		p := in.Options
		if !slices.Contains([]string{"", "sans", "serif", "mono"}, p.Typeface) || !slices.Contains([]string{"", "white", "yellow", "mint"}, p.Ink) || !slices.Contains([]string{"", "black", "navy", "brown"}, p.Backing) || !cinemamodel.ValidLang(p.Primary) || p.Secondary != "" && (!cinemamodel.ValidLang(p.Secondary) || p.Primary == p.Secondary) || p.Font < 60 || p.Font > 200 || p.Bottom < 0 || p.Bottom > 40 || p.Opacity < 0 || p.Opacity > 100 {
			return nil, platform.Bad("Check your caption preferences")
		}
		o := l.Options
		if !a.Hidden() && (p.Primary != o.Primary || p.Secondary != o.Secondary || p.Hearing != o.Hearing || p.Embedded != o.Embedded || p.Retry != o.Retry || p.Auto != o.Auto || o.Original != p.Original) {
			if _, e = tx.ExecContext(ctx, `DELETE FROM cinema_caption_jobs j USING cinema_objects o WHERE j.item=o.id AND o.owner=$1`, a.ID); e != nil {
				return nil, e
			}
		}
		l.Options = p
	case "edit", "create", "share":
		legacy, _, e := cinemamodel.CinemaCollections(ctx, tx, a)
		if e != nil {
			return nil, e
		}
		groups, media, e := cinemamodel.ShelfData(ctx, tx, a, l, legacy)
		if e != nil {
			return nil, e
		}
		old := cinemamodel.PickShelf(groups, id)
		if in.Operation == "create" && id == "" {
			id = "custom-" + platform.RandomID()
			in.Shelf.ID = id
			old = &cinemamodel.CinemaShelf{ID: id}
		}
		if old == nil || (in.Operation != "share" && in.Shelf.Revision != l.Revision) {
			return nil, changed
		}
		if in.Operation == "share" {
			if a.Hidden() || !slices.Equal(old.Items, in.Shelf.Items) || in.Shared && !in.Confirm {
				return nil, platform.Forbidden
			}
			old.Household = in.Shared
			in.Shelf = *old
		}
		g := in.Shelf
		g.Household = old.Household
		if len(g.Sections) > 500 {
			return nil, platform.Bad("Too many sections")
		}
		for key, name := range g.Sections {
			n, err := strconv.Atoi(key)
			if err != nil || n < 0 || n > 9999 || strconv.Itoa(n) != key || len(name) > 160 || strings.TrimSpace(name) == "" {
				return nil, platform.Bad("Check section names")
			}
		}
		g.Name = strings.TrimSpace(g.Name)
		if g.Name == "" || len(g.Name) > 1000 || len(g.Items) == 0 || len(g.Items) > 20000 || !slices.Contains(cinemamodel.ScreenTypes, g.Type) || !slices.Contains([]string{"episodes", "release", "chronological", "manual"}, g.Order) {
			return nil, platform.Bad("Check the collection name, type and order")
		}
		ids := map[string]bool{}
		slots := map[string]cinemamodel.CinemaSlot{}
		for _, item := range g.Items {
			if _, ok := media[item]; !ok || ids[item] {
				return nil, changed
			}
			ids[item] = true
			if s, ok := g.Slots[item]; ok {
				if s.Through != 0 && (s.Through < s.Episode || s.Through > s.Episode+30) || s.Episode < 0 || s.Episode > 99999 || s.Season < 0 || s.Season > 9999 || s.Chronology < 0 || s.Chronology > 99999 || s.Part < 0 || s.Part > 99999 {
					return nil, platform.Bad("Check the season or installment number")
				}
				if g.Type == "Movie" {
					s.Part = 1
				}
				slots[item] = s
			}
		}
		for _, v := range old.Items {
			if !ids[v] {
				return nil, changed
			}
		}
		if in.Operation != "share" && g.Household && !in.Confirm && slices.ContainsFunc(g.Items, func(item string) bool { return !slices.Contains(old.Items, item) }) {
			return nil, platform.Bad("Confirm adding titles to a shared collection")
		}
		changeAccess := in.Operation == "share" || (g.Household && in.Confirm && slices.ContainsFunc(g.Items, func(item string) bool { return !slices.Contains(old.Items, item) }))
		if !a.Hidden() && changeAccess {
			l.Previous, l.UndoUntil = nil, 0
			if _, e = tx.ExecContext(ctx, "UPDATE cinema_objects SET share=$3,version=version+1,changed=now() WHERE owner=$1 AND id=ANY($2) AND NOT concealed AND state='ready' AND share<>$3", a.ID, g.Items, g.Household); e != nil {
				return nil, e
			}
		}
		// Only existing, authorized artwork can be inherited. Never accept a
		// client-supplied cover id or source reference.
		g.CoverID = old.CoverID
		g.CoverStamp = old.CoverStamp
		g.HasCover = old.HasCover
		g.Sources = slices.Clone(old.Sources)
		g.Seasons = map[string]string{}
		for k, v := range old.Seasons {
			g.Seasons[k] = v
		}
		g.Slots = slots
		g.Custom = true
		if photo := in.Collection.CoverPhoto; photo != nil && in.Operation != "share" {
			key := "art-" + platform.Digest(id+"/"+in.SeasonArt)
			if in.SeasonArt != "" {
				num, err := strconv.Atoi(in.SeasonArt)
				if err != nil || num < 0 || num > 9999 {
					return nil, platform.Bad("Choose a season")
				}
			}
			if len(*photo) == 0 {
				key = ""
			} else {
				data, _, err := healthmodel.PreparePhoto(bytes.NewReader(*photo), 1440, 0)
				if err != nil {
					return nil, err
				}
				sealed, err := cinemamodel.CinemaCrypt(a.ID, a.Hidden(), "layout-art/"+key, data, true)
				if err != nil {
					return nil, err
				}
				_, err = tx.ExecContext(ctx, `INSERT INTO cinema_art(owner,concealed,id,image) VALUES($1,$2,$3,$4) ON CONFLICT(owner,concealed,id) DO UPDATE SET image=excluded.image`, a.ID, a.Hidden(), key, sealed)
				if err != nil {
					return nil, err
				}
				if a.Quota > 0 {
					var used int64
					if err = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes),0) FROM cinema_storage WHERE owner=$1", a.ID).Scan(&used); err != nil {
						return nil, err
					}
					if used > int64(a.Quota)<<20 {
						return nil, platform.Problem{Code: 413, Text: "Cinema storage is full"}
					}
				}
			}
			if in.SeasonArt == "" {
				g.CoverID = key
				g.CoverStamp = platform.RandomID()
				g.HasCover = key != ""
			} else {
				g.Seasons[in.SeasonArt] = key
			}
			if key == "" {
				_, e = tx.ExecContext(ctx, "DELETE FROM cinema_art WHERE owner=$1 AND concealed=$2 AND id=$3", a.ID, a.Hidden(), "art-"+platform.Digest(id+"/"+in.SeasonArt))
				if e != nil {
					return nil, e
				}
			}
		}
		cinemamodel.FillShelf(&g, media)
		if in.Operation != "share" {
			refresh = slices.Clone(g.Items)
		}
		// Keep temporarily removed titles in the layout so restoring a file
		// restores its slot. Never alter the source memberships.
		next := []cinemamodel.CinemaShelf{}
		for _, prior := range l.Groups {
			if prior.ID == id {
				for _, v := range prior.Items {
					if _, ok := media[v]; !ok {
						g.Items = append(g.Items, v)
						g.Slots[v] = prior.Slots[v]
					}
				}
			} else if len(prior.Items) > 0 {
				next = append(next, prior)
			}
		}
		l.Groups = append([]cinemamodel.CinemaShelf{g}, next...)
	case "reset":
		if !in.Confirm {
			return nil, platform.Bad("Confirm reset")
		}
		for _, group := range l.Groups {
			if group.ID == id && group.Household {
				return nil, platform.Bad("Stop sharing before resetting this collection")
			}
		}
		l.Groups = slices.DeleteFunc(l.Groups, func(g cinemamodel.CinemaShelf) bool {
			if g.ID == id {
				refresh = g.Items
				return true
			}
			return false
		})
	default:
		return nil, platform.Missing
	}
	l.Revision++
	raw, e := json.Marshal(l)
	if e != nil {
		return nil, e
	}
	buf, e := cinemamodel.CinemaCrypt(a.ID, a.Hidden(), "cinema-layout", raw, true)
	if e != nil {
		return nil, e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO cinema_layouts(owner,concealed,payload,revision) VALUES($1,$2,$3,$4) ON CONFLICT(owner,concealed) DO UPDATE SET payload=excluded.payload,revision=excluded.revision`, a.ID, a.Hidden(), buf, l.Revision)
	if e == nil && len(refresh) > 0 && !a.Hidden() {
		_, e = tx.ExecContext(ctx, "DELETE FROM cinema_caption_jobs WHERE item=ANY($1)", refresh)
	}
	return platform.Fields{"id": id, "revision": l.Revision}, e
}

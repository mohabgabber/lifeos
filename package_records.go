package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"lifeos/internal/shield"
	"io"
	"net/http"
	"strings"
	"time"
)

// Small structured packages use a single stored member. Reject any disagreement
// between the local ZIP header inspected by clients and the central directory.
var recordModules = map[string][2]string{
	"projects": {"projects", "structure"},
	"music":    {"music", "podcasts"}, "toolbox": {"toolbox", "recipes"},
	"shield": {"shield", "blocklist"}, "finance": {"finance", "templates"}, "cinema": {"cinema", "collections"},
	"daily": {"daily", "tasks"}, "markets": {"markets", "watchlist"},
}

// Every revision identifies both the app and a supported content type.
var typedPackages = map[string]map[string]string{
	"daily": {"events": "event", "appointments": "appointment", "shifts": "shift", "routines": "routine", "blocks": "block", "groceries": "grocery", "plans": "plan"},
	"music": {"playlists": "playlists", "stations": "stations"},
}

type recordsManifest struct {
	packageEnvelope
	Schema   string            `json:"schema"`
	ID       string            `json:"package_id"`
	Revision int               `json:"revision"`
	Records  []json.RawMessage `json:"records"`
}

func readPackage(b []byte, app string) (recordsManifest, error) {
	var m recordsManifest
	invalid := bad("Use one stored manifest.json, version 2.0 and the supported destination and record fields")
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil || len(b) > 520<<10 || len(z.File) != 1 {
		return m, invalid
	}
	f := z.File[0]
	if !storedPackageHeader(bytes.NewReader(b), f) {
		return m, invalid
	}
	r, e := f.Open()
	if e != nil {
		return m, invalid
	}
	defer r.Close()
	data, e := io.ReadAll(r)
	want, ok := recordModules[app]
	if e != nil || !unambiguousManifest(data) || !strictData(data, &m) || !ok || m.Format != "lifeos" || m.FormatVersion != "2.0" || m.Schema != "lifeos.records/1" || m.Destination == nil || m.Destination.App != want[0] || (m.Destination.Module != want[1] && typedPackages[app][m.Destination.Module] == "") || !dailyKey.MatchString(m.ID) || m.Revision < 1 || m.Revision > 100000000 || len(m.Records) == 0 || len(m.Records) > 100 {
		return m, invalid
	}
	return m, nil
}
func importRecords(a appRequest, r *http.Request) (any, error) {
	var in struct {
		Archive []byte
		Review  []string
	}
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	m, e := readPackage(in.Archive, a.App)
	if e != nil {
		return nil, e
	}
	if a.App == "shield" {
		if len(in.Review) != len(m.Records) {
			return nil, bad("Review every domain and device before importing")
		}
		for i, raw := range m.Records {
			var row struct {
				Data struct{ Device, Domain string }
			}
			if json.Unmarshal(raw, &row) != nil || in.Review[i] != row.Data.Device+" / "+row.Data.Domain {
				return nil, bad("Review the device and domains again")
			}
		}
	}
	marker, e := a.personal("package-receipt", digest(m.ID))
	if e != nil {
		return nil, e
	}
	// An interrupted response can leave a successfully committed batch on
	// the client. Retry the identical revision harmlessly, but never substitute
	// new records under an already imported revision.
	fingerprint := digest(string(in.Archive))
	if marker.Version > 0 {
		var prior struct {
			Revision    int
			Fingerprint string
		}
		if json.Unmarshal(marker.Data, &prior) != nil {
			return nil, bad("Unreadable package history")
		}
		if prior.Revision == m.Revision && prior.Fingerprint == fingerprint {
			return fields{"added": 0, "skipped": len(m.Records), "duplicate": true}, nil
		}
		if m.Revision <= prior.Revision {
			return nil, bad("This package already has an equal or newer revision. Advance the revision before adding records.")
		}
	}
	var base string
	if a.App == "markets" {
		if e = a.tx.QueryRowContext(a.ctx, "SELECT currency FROM household").Scan(&base); e != nil {
			return nil, e
		}
	}
	seen := map[string]bool{}
	count := 0
	for _, raw := range m.Records {
		if a.ctx.Err() != nil {
			return nil, a.ctx.Err()
		}
		var record struct {
			ID   string          `json:"id"`
			Data json.RawMessage `json:"data"`
		}
		if !strictData(raw, &record) || !dailyKey.MatchString(record.ID) {
			return nil, bad("Use a stable ID and a data object for each record")
		}
		if seen[record.ID] {
			return nil, bad("Duplicate record ID in this package")
		}
		seen[record.ID] = true
		id := digest(m.ID + "\x00" + record.ID)
		imported, e := a.personal("package-record", id)
		if e != nil {
			return nil, e
		}
		if imported.Version > 0 {
			continue
		}
		if e = addTypedRecord(a, record.Data, id, base, m.Destination.Module); e != nil {
			return nil, e
		}
		if _, e = a.save(imported, fields{"revision": m.Revision}); e != nil {
			return nil, e
		}
		count++
	}
	_, e = a.save(marker, fields{"revision": m.Revision, "status": "Imported", "added": count, "fingerprint": fingerprint})
	return fields{"added": count, "skipped": len(m.Records) - count}, e
}
func addRecord(a appRequest, raw []byte, id, base string) error {
	invalid := bad("Check record fields, lengths and supported values in the package prompt")
	switch a.App {
	case "projects":
		return importProject(a, raw)
	case "toolbox":
		var recipe tbRecipe
		if !strictData(raw, &recipe) {
			return invalid
		}
		if e := tbCheckRecipe(&recipe); e != nil {
			return e
		}
		_, e := a.save(appItem{Kind: "recipe", Audience: "private"}, recipe)
		return e
	case "music":
		var src struct{ URL, Title string }
		if !strictData(raw, &src) || strings.TrimSpace(src.URL) == "" {
			return invalid
		}
		_, e := musicPodcasts(a, "subscribe", musicInput{Feed: podcastConfig{Title: src.Title, URL: src.URL, Private: true}})
		return e
	case "cinema":
		var c struct {
			Name  string
			Items []string
		}
		if !strictData(raw, &c) {
			return invalid
		}
		_, e := saveManualCollection(a.ctx, a.tx, cinemaActor{member: a.member, session: a.Session, age: a.CinemaAge, enabled: a.Allowed}, cinemaCollection{Name: c.Name, Items: c.Items})
		return e
	case "finance":
		var f financeTemplate
		if !strictData(raw, &f) || !f.valid() {
			return invalid
		}
		_, e := a.save(appItem{Kind: "template", Audience: "private"}, f)
		return e
	case "shield":
		var b struct{ Domain, Device string }
		if !strictData(raw, &b) || !shield.Domain(b.Domain) || !packagePeer.MatchString(b.Device) {
			return invalid
		}
		var permitted bool
		if e := a.tx.QueryRowContext(a.ctx, "SELECT true FROM shield_peer WHERE id=$1 AND owner=$2 AND NOT mesh_only AND NOT managed FOR SHARE", b.Device, a.ID).Scan(&permitted); e != nil || !permitted {
			return forbidden
		}
		x, e := a.personal("rule", b.Device+"/"+digest(b.Domain))
		if e != nil {
			return e
		}
		if x.Version > 0 {
			return bad("A rule already exists for this domain. Remove the conflict before importing.")
		}
		x.Parent = b.Device
		_, e = a.save(x, shield.Rule{Domain: b.Domain, Start: time.Now().Unix()})
		return e
	case "daily":
		var task struct {
			Title, Note, Zone string
			Start             int64
		}
		if !strictData(raw, &task) || task.Start < 1 {
			return invalid
		}
		v := dailyRecord{Kind: "task", Title: task.Title, Note: task.Note, Start: task.Start, End: task.Start, Zone: task.Zone, Source: "LifeOS package"}
		return dailyApply(a, dailyAccess{"daily": a}, dailyChange{Token: "pack/" + id, Entry: v})
	case "markets":
		var watch struct{ Symbol string }
		if !strictData(raw, &watch) {
			return invalid
		}
		if _, ok := listedInstrument(a, watch.Symbol, base); !ok {
			return invalid
		}
		x, e := a.personal("watchlist", "")
		if e != nil {
			return e
		}
		var list []string
		if x.Version > 0 && json.Unmarshal(x.Data, &list) != nil {
			return invalid
		}
		for _, s := range list {
			if s == watch.Symbol {
				return nil
			}
		}
		if len(list) >= 500 {
			return bad("This package would exceed the watchlist capacity")
		}
		_, e = a.save(x, append(list, watch.Symbol))
		return e
	}
	return forbidden
}

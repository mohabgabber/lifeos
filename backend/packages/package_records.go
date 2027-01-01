package packages

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	academymodel "lifeos/backend/academy/model"
	cinemamodel "lifeos/backend/cinema/model"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	dailysessions "lifeos/backend/daily/sessions"
	"lifeos/backend/internal/platform"
	"lifeos/backend/internal/shield"
	marketsmodel "lifeos/backend/markets/model"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	projectsmodel "lifeos/backend/projects/model"
	toolboxmodel "lifeos/backend/toolbox/model"
	"net/http"
	"strings"
	"time"
)

// Small structured packages use a single stored member. Reject any disagreement
// between the local ZIP header inspected by clients and the central directory.
var RecordModules = map[string][2]string{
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
	PackageEnvelope
	Schema   string            `json:"schema"`
	ID       string            `json:"package_id"`
	Revision int               `json:"revision"`
	Records  []json.RawMessage `json:"records"`
}

func ReadPackage(b []byte, app string) (recordsManifest, error) {
	var m recordsManifest
	invalid := platform.Bad("Use one stored manifest.json, version 2.0 and the supported destination and record fields")
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil || len(b) > 520<<10 || len(z.File) != 1 {
		return m, invalid
	}
	f := z.File[0]
	if !StoredPackageHeader(bytes.NewReader(b), f) {
		return m, invalid
	}
	r, e := f.Open()
	if e != nil {
		return m, invalid
	}
	defer r.Close()
	data, e := io.ReadAll(r)
	want, ok := RecordModules[app]
	if e != nil || !UnambiguousManifest(data) || !academymodel.StrictData(data, &m) || !ok || m.Format != "lifeos" || m.FormatVersion != "2.0" || m.Schema != "lifeos.records/1" || m.Destination == nil || m.Destination.App != want[0] || (m.Destination.Module != want[1] && typedPackages[app][m.Destination.Module] == "") || !dailymodel.DailyKey.MatchString(m.ID) || m.Revision < 1 || m.Revision > 100000000 || len(m.Records) == 0 || len(m.Records) > 100 {
		return m, invalid
	}
	return m, nil
}

func ImportRecords(a platform.AppRequest, r *http.Request) (any, error) {
	var in struct {
		Archive []byte
		Review  []string
	}
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	m, e := ReadPackage(in.Archive, a.App)
	if e != nil {
		return nil, e
	}
	if a.App == "shield" {
		if len(in.Review) != len(m.Records) {
			return nil, platform.Bad("Review every domain and device before importing")
		}
		for i, raw := range m.Records {
			var row struct {
				Data struct{ Device, Domain string }
			}
			if json.Unmarshal(raw, &row) != nil || in.Review[i] != row.Data.Device+" / "+row.Data.Domain {
				return nil, platform.Bad("Review the device and domains again")
			}
		}
	}
	marker, e := a.Personal("package-receipt", platform.Digest(m.ID))
	if e != nil {
		return nil, e
	}
	// An interrupted response can leave a successfully committed batch on
	// the client. Retry the identical revision harmlessly, but never substitute
	// new records under an already imported revision.
	fingerprint := platform.Digest(string(in.Archive))
	if marker.Version > 0 {
		var prior struct {
			Revision    int
			Fingerprint string
		}
		if json.Unmarshal(marker.Data, &prior) != nil {
			return nil, platform.Bad("Unreadable package history")
		}
		if prior.Revision == m.Revision && prior.Fingerprint == fingerprint {
			return platform.Fields{"added": 0, "skipped": len(m.Records), "duplicate": true}, nil
		}
		if m.Revision <= prior.Revision {
			return nil, platform.Bad("This package already has an equal or newer revision. Advance the revision before adding records.")
		}
	}
	var base string
	if a.App == "markets" {
		if e = a.Tx.QueryRowContext(a.Ctx, "SELECT currency FROM household").Scan(&base); e != nil {
			return nil, e
		}
	}
	seen := map[string]bool{}
	count := 0
	for _, raw := range m.Records {
		if a.Ctx.Err() != nil {
			return nil, a.Ctx.Err()
		}
		var record struct {
			ID   string          `json:"id"`
			Data json.RawMessage `json:"data"`
		}
		if !academymodel.StrictData(raw, &record) || !dailymodel.DailyKey.MatchString(record.ID) {
			return nil, platform.Bad("Use a stable ID and a data object for each record")
		}
		if seen[record.ID] {
			return nil, platform.Bad("Duplicate record ID in this package")
		}
		seen[record.ID] = true
		id := platform.Digest(m.ID + "\x00" + record.ID)
		imported, e := a.Personal("package-record", id)
		if e != nil {
			return nil, e
		}
		if imported.Version > 0 {
			continue
		}
		if e = addTypedRecord(a, record.Data, id, base, m.Destination.Module); e != nil {
			return nil, e
		}
		if _, e = a.Save(imported, platform.Fields{"revision": m.Revision}); e != nil {
			return nil, e
		}
		count++
	}
	_, e = a.Save(marker, platform.Fields{"revision": m.Revision, "status": "Imported", "added": count, "fingerprint": fingerprint})
	return platform.Fields{"added": count, "skipped": len(m.Records) - count}, e
}

func addRecord(a platform.AppRequest, raw []byte, id, base string) error {
	invalid := platform.Bad("Check record fields, lengths and supported values in the package prompt")
	switch a.App {
	case "projects":
		return projectsmodel.ImportProject(a, raw)
	case "toolbox":
		var recipe toolboxmodel.TbRecipe
		if !academymodel.StrictData(raw, &recipe) {
			return invalid
		}
		if e := toolboxmodel.TbCheckRecipe(&recipe); e != nil {
			return e
		}
		_, e := a.Save(platform.AppItem{Kind: "recipe", Audience: "private"}, recipe)
		return e
	case "music":
		var src struct{ URL, Title string }
		if !academymodel.StrictData(raw, &src) || strings.TrimSpace(src.URL) == "" {
			return invalid
		}
		_, e := musicservice.MusicPodcasts(a, "subscribe", musicservice.MusicInput{Feed: musicmodel.PodcastConfig{Title: src.Title, URL: src.URL, Private: true}})
		return e
	case "cinema":
		var c struct {
			Name  string
			Items []string
		}
		if !academymodel.StrictData(raw, &c) {
			return invalid
		}
		_, e := cinemamodel.SaveManualCollection(a.Ctx, a.Tx, cinemamodel.CinemaActor{Member: a.Member, Session: a.Session, Age: a.CinemaAge, Enabled: a.Allowed}, cinemamodel.CinemaCollection{Name: c.Name, Items: c.Items})
		return e
	case "finance":
		var f FinanceTemplate
		if !academymodel.StrictData(raw, &f) || !f.Valid() {
			return invalid
		}
		_, e := a.Save(platform.AppItem{Kind: "template", Audience: "private"}, f)
		return e
	case "shield":
		var b struct{ Domain, Device string }
		if !academymodel.StrictData(raw, &b) || !shield.Domain(b.Domain) || !packagePeer.MatchString(b.Device) {
			return invalid
		}
		var permitted bool
		if e := a.Tx.QueryRowContext(a.Ctx, "SELECT true FROM shield_peer WHERE id=$1 AND owner=$2 AND NOT mesh_only AND NOT managed FOR SHARE", b.Device, a.ID).Scan(&permitted); e != nil || !permitted {
			return platform.Forbidden
		}
		x, e := a.Personal("rule", b.Device+"/"+platform.Digest(b.Domain))
		if e != nil {
			return e
		}
		if x.Version > 0 {
			return platform.Bad("A rule already exists for this domain. Remove the conflict before importing.")
		}
		x.Parent = b.Device
		_, e = a.Save(x, shield.Rule{Domain: b.Domain, Start: time.Now().Unix()})
		return e
	case "daily":
		var task struct {
			Title, Note, Zone string
			Start             int64
		}
		if !academymodel.StrictData(raw, &task) || task.Start < 1 {
			return invalid
		}
		v := dailyrecords.DailyRecord{Kind: "task", Title: task.Title, Note: task.Note, Start: task.Start, End: task.Start, Zone: task.Zone, Source: "LifeOS package"}
		return dailysessions.DailyApply(a, dailymodel.DailyAccess{"daily": a}, dailyrecords.DailyChange{Token: "pack/" + id, Entry: v})
	case "markets":
		var watch struct{ Symbol string }
		if !academymodel.StrictData(raw, &watch) {
			return invalid
		}
		if _, ok := marketsmodel.ListedInstrument(a, watch.Symbol, base); !ok {
			return invalid
		}
		x, e := a.Personal("watchlist", "")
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
			return platform.Bad("This package would exceed the watchlist capacity")
		}
		_, e = a.Save(x, append(list, watch.Symbol))
		return e
	}
	return platform.Forbidden
}

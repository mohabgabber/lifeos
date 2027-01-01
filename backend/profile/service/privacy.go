package service

import (
	"archive/zip"
	"database/sql"
	"encoding/json"
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	identitymodel "lifeos/backend/identity/model"
	"lifeos/backend/internal/platform"
	"lifeos/backend/journal"
	profilemodel "lifeos/backend/profile/model"
	"net/http"
	"os"
	"time"
)

// Stream one page at a time. Only the central directory and the active page
// or attachment are retained. No plaintext spool file is written on the server.
type PrivacyArchive struct {
	Zip *zip.Writer `json:"-"`
}

func (z PrivacyArchive) Add(name string, data []byte) error {
	f, err := z.Zip.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return err
}

func (z PrivacyArchive) routeData(a platform.AppRequest, start, end time.Time, all bool) error {
	if all {
		places, _, err := dailymodel.RouteIndex(a)
		if err != nil {
			return err
		}
		data, err := json.Marshal(places)
		if err != nil {
			return err
		}
		if err = z.Add("routes/places.json", data); err != nil {
			return err
		}
	}
	rows, err := a.Tx.QueryContext(a.Ctx, "SELECT day,payload FROM lifeos_route_day WHERE member=$1 AND day>=$2 AND day<$3 ORDER BY day", a.ID, start.UnixMilli()/dailymodel.RouteDay, end.UnixMilli()/dailymodel.RouteDay)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err = a.Check(); err != nil {
			return err
		}
		var day int64
		var payload []byte
		if err = rows.Scan(&day, &payload); err != nil {
			return err
		}
		points, err := dailymodel.DecodeRouteDay(a.ID, day, payload)
		if err != nil {
			return err
		}
		data, err := json.Marshal(points)
		if err != nil {
			return err
		}
		if err = z.Add("routes/"+time.UnixMilli(day*dailymodel.RouteDay).UTC().Format(time.DateOnly)+".json", data); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (z PrivacyArchive) extraMedia(a platform.AppRequest, x platform.AppItem) error {
	if a.App == "health" && x.Kind == healthmodel.PhotoKind {
		var f platform.AppFile
		err := a.Tx.QueryRowContext(a.Ctx, "SELECT id,total,checksum FROM lifeos_file WHERE app=$1 AND owner=$2 AND item=$3 AND slot='photo' AND checksum<>'' AND received=total AND mime='image/jpeg'", a.App, a.ID, x.ID).Scan(&f.ID, &f.Size, &f.Checksum)
		if err != nil {
			return err
		}
		data, checksum, err := a.ReadSealedParts(f, healthmodel.ProgressBytes)
		if err != nil {
			return err
		}
		if f.Size > healthmodel.ProgressBytes || checksum != f.Checksum {
			return platform.Missing
		}
		return z.Add(fmt.Sprintf("attachments/%x.jpg", []byte(x.ID)), data)
	}
	if a.App == platform.MindJournal {
		var m dailymodel.MindRecord
		if err := json.Unmarshal(x.Data, &m); err != nil {
			return err
		}
		if m.VoiceSeconds > 0 {
			result, err := dailymodel.JournalVoice(a, dailymodel.MindInput{ID: x.ID, Version: x.Version})
			if err != nil {
				return err
			}
			return z.Add(fmt.Sprintf("attachments/%x.pcm", []byte(x.ID)), result.(platform.Fields)["voice"].([]byte))
		}
	}
	return nil
}

func PrivacyData(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Scope, CurrentPassword, Code, Confirmation, From, Through string }
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	app, kinds := profilemodel.PrivacyScope(in.Scope)
	op := r.PathValue("operation")
	if op == "providers" {
		// Never expose provider addresses, secrets, or locked account settings.
		tx, err := s.Db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		out := platform.Fields{"cloudflare": dailymodel.CoachConfigured(), "whisper": os.Getenv("DIARY_STT_URL") != ""}
		for _, id := range []string{"daily", "health"} {
			session, err := s.AppSession(r.Context(), tx, r, id)
			if err != nil {
				return nil, err
			}
			if session.Check() != nil {
				continue
			}
			a := platform.AppRequest{Ctx: r.Context(), Tx: tx, AppSession: session}
			_, profile, err := dailymodel.DecodeCoach(a.PersonalSnapshot("coach-profile", "settings"))
			if err != nil {
				return nil, err
			}
			if session.Check() != nil {
				continue
			}
			out[id] = dailymodel.CoachConfigured() && profile["cloud"] == "yes"
			if id == "health" {
				out["photos"] = out[id] == true && profile["photo"] == "yes"
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		return out, tx.Commit()
	}
	if app == "" || (op != "export" && op != "delete") {
		return nil, platform.Missing
	}
	deleting := op == "delete"
	if deleting && (in.Confirmation != "DELETE "+in.Scope || in.From != "" || in.Through != "") {
		return nil, platform.Bad("Confirm the selected category")
	}
	start, end := time.Unix(0, 0), time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	if in.From != "" || in.Through != "" {
		var e, errorEnd error
		start, e = time.Parse("2006-01-02", in.From)
		end, errorEnd = time.Parse("2006-01-02", in.Through)
		if e != nil || errorEnd != nil || end.Before(start) {
			return nil, platform.Bad("Check the creation date range")
		}
		end = end.AddDate(0, 0, 1)
	}
	ctx := r.Context()
	key := platform.SessionDigest(r)
	if key == "" {
		return nil, platform.Unauthenticated
	}
	if e := s.Limit(ctx, "security:"+key, 24); e != nil {
		return nil, e
	}
	isolation := sql.LevelRepeatableRead
	if deleting {
		isolation = sql.LevelReadCommitted
	}
	tx, e := s.Db.BeginTx(ctx, &sql.TxOptions{Isolation: isolation})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	session, e := s.AppSession(ctx, tx, r, app)
	if e != nil {
		return nil, e
	}
	if e = session.Check(); e != nil {
		return nil, e
	}
	// Some Daily records are protected by a second module PIN.
	if other := dailymodel.DailyScope(kinds[0]); app == "daily" && other != "daily" {
		parent, err := s.AppSession(ctx, tx, r, other)
		if err != nil {
			return nil, err
		}
		if err = parent.Check(); err != nil {
			return nil, err
		}
		if parent.Until.Before(session.Until) {
			session.Until = parent.Until
		}
	}
	a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: session}
	var hash string
	if e = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1 AND active", a.ID).Scan(&hash); e != nil {
		return nil, e
	}
	if !platform.PasswordValid(in.CurrentPassword) || !s.Matches(in.CurrentPassword, hash) {
		return nil, platform.Bad("Check your current password")
	}
	if e = identitymodel.VerifyFactor(s, ctx, tx, a.ID, in.Code); e != nil {
		return nil, e
	}
	w.Header().Set("Cache-Control", "no-store")
	if deleting {
		count, e := profilemodel.PrivacyClear(a, in.Scope, kinds)
		if e != nil {
			return nil, e
		}
		if e = session.Check(); e != nil {
			return nil, e
		}
		if e = platform.SecurityAudit(ctx, tx, a.ID, "privacy-delete", key); e != nil {
			return nil, e
		}
		return platform.Fields{"deleted": count, "member": a.ID}, tx.Commit()
	}
	select {
	case profilemodel.PrivacyExports <- struct{}{}:
		defer func() { <-profilemodel.PrivacyExports }()
	default:
		return nil, platform.Problem{Code: 503, Text: "Another private export is running. Try again shortly."}
	}
	// Do not finalize a ZIP until the entire snapshot and audit have succeeded.
	// A failed late read aborts the stream instead of appending a JSON error.
	stream := &profilemodel.PrivacyStream{W: w, Session: session, Scope: in.Scope}
	z := PrivacyArchive{zip.NewWriter(stream)}
	err := z.write(a, in.Scope, kinds, start, end, in.From == "")
	if err == nil {
		err = session.Check()
	}
	if err == nil {
		err = platform.SecurityAudit(ctx, tx, a.ID, "privacy-export", key)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err == nil {
		err = z.Zip.Close()
	}
	if err != nil && stream.Started {
		panic(http.ErrAbortHandler)
	}
	return nil, err
}

func (z PrivacyArchive) write(a platform.AppRequest, scope string, kinds []string, start, end time.Time, all bool) error {
	app, tx, ctx := a.App, a.Tx, a.Ctx
	if scope == "routes" {
		if err := z.routeData(a, start, end, all); err != nil {
			return err
		}
	}
	cursor := ""
	for {
		rows, err := tx.QueryContext(ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.audience='private' AND i.kind=ANY($3) AND i.created>=$4 AND i.created<$5 AND i.id>$6 ORDER BY i.id LIMIT 12", app, a.ID, kinds, start, end, cursor)
		if err != nil {
			return err
		}
		var items []platform.AppItem
		for rows.Next() {
			x, err := a.ReadItem(rows)
			if err != nil {
				rows.Close()
				return err
			}
			items = append(items, x)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		for _, item := range items {
			if err := a.Check(); err != nil {
				return err
			}
			cursor = item.ID
			if err := z.extraMedia(a, item); err != nil {
				return err
			}
			if app == "diary" {
				var entry journal.DiaryEntry
				if err = json.Unmarshal(item.Data, &entry); err != nil {
					return err
				}
				var voice []string
				for _, file := range entry.Media {
					data, mime, err := journal.DiaryRead(a, file.ID)
					if err != nil {
						return err
					}
					ext := map[string]string{"audio/wav": "wav", "image/jpeg": "jpg", "image/png": "png", "image/webp": "webp"}[mime]
					if ext == "" {
						ext = "bin"
					}
					if ext == "wav" {
						voice = append(voice, file.ID)
					}
					if err = z.Add(fmt.Sprintf("attachments/%x.%s", []byte(file.ID), ext), data); err != nil {
						return err
					}
				}
				if len(voice) > 0 && entry.Transcript == "" {
					saved := []journal.DiaryEntry{entry}
					if err = journal.DiaryTranscripts(a, saved, voice); err != nil {
						return err
					}
					item.Data, err = json.Marshal(saved[0])
					if err != nil {
						return err
					}
				}
			}
			data, err := json.MarshalIndent(item, "", "  ")
			if err != nil {
				return err
			}
			if err = z.Add(fmt.Sprintf("records/%x.json", []byte(item.ID)), data); err != nil {
				return err
			}
		}
		if len(items) < 12 {
			break
		}
	}
	return z.Add("README.txt", []byte("LifeOS private "+scope+" export. Records are UTF-8 JSON. Attachments use the hexadecimal UTF-8 form of their media IDs (record IDs for progress photos and earlier voice notes). Raw PCM is 16 kHz mono signed 16-bit little endian. Route points use UTC epoch milliseconds. Saved place names are only in all-date downloads. Protect this unencrypted archive."))
}

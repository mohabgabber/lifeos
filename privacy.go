package main

import (
	"archive/zip"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"
)

// Private categories are deliberately explicit. Never export another member's
// shared items, application credentials, internal state or hidden libraries.
func privacyScope(id string) (string, []string) {
	switch id {
	case "diary":
		return "diary", []string{"entry"}
	case "browser":
		return "daily", []string{"browser", "usage"}
	case "health":
		return "health", []string{"entry", "pantry"}
	case "mind":
		return "mind", mindKinds("mind")
	case "routes":
		return "daily", []string{"place"}
	case "planning":
		return "daily", []string{"task", "event", "appointment", "shift", "block", "plan", "grocery"}
	case "time":
		return "daily", []string{"work", "timeline", "completion"}
	case "wellbeing":
		return "daily", []string{"sleep", "activity", "measurement", "nutrition", "photo", "recipe", "training", "coffee", "medication"}
	case "reflections":
		return "daily", []string{"meditation", "reflection", "thought", "soundscape", "focus-log"}
	case "profile":
		return "health", []string{"coach-profile"}
	case "coaching":
		return "daily", []string{"coach-profile"}
	case "goals":
		return "health", []string{"goals", "goal-history", "planner"}
	case "photos":
		return "health", []string{photoKind}
	case "writing":
		return mindJournal, mindKinds(mindJournal)
	}
	return "", nil
}

// Keep an erasure boundary for automatic imports. For day totals the first
// safe cumulative sample starts on the next day. No raw content is retained.
func privacyCutoff(a appRequest, scope string) (int64, error) {
	var ms int64
	err := a.tx.QueryRowContext(a.ctx, "SELECT coalesce((SELECT floor(extract(epoch from cleared)*1000)::bigint FROM lifeos_privacy_clear WHERE member=$1 AND scope=$2),0)", a.ID, scope).Scan(&ms)
	return ms, err
}

func privacyLock(a appRequest) error {
	// Same lock as Daily device imports, offline mutations and route edits.
	_, err := a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", a.ID)
	return err
}

// Identifiers for retryable Journal drafts and Health entries are already
// opaque and member-bound. A deleted retry cannot be submitted as a new row.
func privacyErased(a appRequest, id string) (bool, error) {
	var erased bool
	err := a.tx.QueryRowContext(a.ctx, "SELECT EXISTS(SELECT 1 FROM lifeos_privacy_tombstone WHERE member=$1 AND app=$2 AND item=$3)", a.ID, a.App, id).Scan(&erased)
	return erased, err
}

func privacyClear(a appRequest, scope string, kinds []string) (int64, error) {
	if err := privacyLock(a); err != nil {
		return 0, err
	}
	if _, err := a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_privacy_clear(member,scope) VALUES($1,$2) ON CONFLICT(member,scope) DO UPDATE SET cleared=clock_timestamp()", a.ID, scope); err != nil {
		return 0, err
	}
	if scope == "diary" || scope == "health" {
		if _, err := a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_privacy_tombstone(member,app,item) SELECT owner,app,id FROM lifeos_item WHERE owner=$1 AND app=$2 AND audience='private' AND kind=ANY($3) ON CONFLICT DO NOTHING", a.ID, a.App, kinds); err != nil {
			return 0, err
		}
	}
	var extra int64
	if scope == "routes" {
		if err := a.tx.QueryRowContext(a.ctx, "SELECT count(*) FROM lifeos_route_day WHERE member=$1", a.ID).Scan(&extra); err != nil {
			return 0, err
		}
		if err := clearRoutes(a); err != nil {
			return 0, err
		}
	}
	if scope == "diary" {
		for _, query := range []string{
			"DELETE FROM lifeos_listen WHERE member=$1 AND app='diary'",
			"DELETE FROM lifeos_listen_position WHERE member=$1 AND app='diary'",
			"DELETE FROM lifeos_item WHERE owner=$1 AND app='diary' AND audience='private' AND kind='media' AND parent IN (SELECT id FROM lifeos_item WHERE owner=$1 AND app='diary' AND audience='private' AND kind='entry')",
		} {
			if _, err := a.tx.ExecContext(a.ctx, query, a.ID); err != nil {
				return 0, err
			}
		}
	}
	// Saved links and reminders must not retain dangling personal references.
	if _, err := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_saved_reference r USING lifeos_item i WHERE r.member=$1 AND r.app=$2 AND i.app=r.app AND i.owner=r.member AND i.id=r.item AND i.audience='private' AND i.kind=ANY($3)", a.ID, a.App, kinds); err != nil {
		return 0, err
	}
	if a.App == "daily" {
		// A summary can reference several items. Only unlink this category and
		// remove a notice if all of its links were in the deletion.
		_, err := a.tx.ExecContext(a.ctx, `WITH gone AS (
		DELETE FROM lifeos_notice_link l USING lifeos_notice n, lifeos_item i
		WHERE n.id=l.notice AND n.member=$1 AND n.app='daily' AND i.owner=n.member
		AND i.app=n.app AND i.audience='private' AND i.kind=ANY($2)
		AND l.item=encode(sha256(convert_to(i.id,'UTF8')),'hex')
		RETURNING l.notice,l.item
	)
	DELETE FROM lifeos_notice n WHERE n.member=$1 AND n.app='daily' AND n.id IN (SELECT notice FROM gone)
	AND NOT EXISTS(SELECT 1 FROM lifeos_notice_link l WHERE l.notice=n.id
	AND NOT EXISTS(SELECT 1 FROM gone g WHERE g.notice=l.notice AND g.item=l.item))`, a.ID, kinds)
		if err != nil {
			return 0, err
		}
	}
	result, err := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_item WHERE app=$1 AND owner=$2 AND audience='private' AND kind=ANY($3)", a.App, a.ID, kinds)
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err = invalidateBriefs(a); err != nil {
		return 0, err
	}
	return n + extra, nil
}

// Stream one page at a time. Only the central directory and the active page
// or attachment are retained. No plaintext spool file is written on the server.
type privacyArchive struct{ zip *zip.Writer }

func (z privacyArchive) add(name string, data []byte) error {
	f, err := z.zip.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return err
}

func (z privacyArchive) routeData(a appRequest, start, end time.Time, all bool) error {
	if all {
		places, _, err := routeIndex(a)
		if err != nil {
			return err
		}
		data, err := json.Marshal(places)
		if err != nil {
			return err
		}
		if err = z.add("routes/places.json", data); err != nil {
			return err
		}
	}
	rows, err := a.tx.QueryContext(a.ctx, "SELECT day,payload FROM lifeos_route_day WHERE member=$1 AND day>=$2 AND day<$3 ORDER BY day", a.ID, start.UnixMilli()/routeDay, end.UnixMilli()/routeDay)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err = a.check(); err != nil {
			return err
		}
		var day int64
		var payload []byte
		if err = rows.Scan(&day, &payload); err != nil {
			return err
		}
		points, err := decodeRouteDay(a.ID, day, payload)
		if err != nil {
			return err
		}
		data, err := json.Marshal(points)
		if err != nil {
			return err
		}
		if err = z.add("routes/"+time.UnixMilli(day*routeDay).UTC().Format(time.DateOnly)+".json", data); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (z privacyArchive) extraMedia(a appRequest, x appItem) error {
	if a.App == "health" && x.Kind == photoKind {
		var f appFile
		err := a.tx.QueryRowContext(a.ctx, "SELECT id,total,checksum FROM lifeos_file WHERE app=$1 AND owner=$2 AND item=$3 AND slot='photo' AND checksum<>'' AND received=total AND mime='image/jpeg'", a.App, a.ID, x.ID).Scan(&f.ID, &f.Size, &f.Checksum)
		if err != nil {
			return err
		}
		data, checksum, err := a.readSealedParts(f, progressBytes)
		if err != nil {
			return err
		}
		if f.Size > progressBytes || checksum != f.Checksum {
			return missing
		}
		return z.add(fmt.Sprintf("attachments/%x.jpg", []byte(x.ID)), data)
	}
	if a.App == mindJournal {
		var m mindRecord
		if err := json.Unmarshal(x.Data, &m); err != nil {
			return err
		}
		if m.VoiceSeconds > 0 {
			result, err := a.journalVoice(mindInput{ID: x.ID, Version: x.Version})
			if err != nil {
				return err
			}
			return z.add(fmt.Sprintf("attachments/%x.pcm", []byte(x.ID)), result.(fields)["voice"].([]byte))
		}
	}
	return nil
}

var privacyExports = make(chan struct{}, 3)

func (s *server) privacyData(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct{ Scope, CurrentPassword, Code, Confirmation, From, Through string }
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	app, kinds := privacyScope(in.Scope)
	op := r.PathValue("operation")
	if op == "providers" {
		// Never expose provider addresses, secrets, or locked account settings.
		tx, err := s.db.BeginTx(r.Context(), nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		out := fields{"cloudflare": coachConfigured(), "whisper": os.Getenv("DIARY_STT_URL") != ""}
		for _, id := range []string{"daily", "health"} {
			session, err := s.appSession(r.Context(), tx, r, id)
			if err != nil {
				return nil, err
			}
			if session.check() != nil {
				continue
			}
			a := appRequest{r.Context(), tx, session}
			_, profile, err := decodeCoach(a.personalSnapshot("coach-profile", "settings"))
			if err != nil {
				return nil, err
			}
			if session.check() != nil {
				continue
			}
			out[id] = coachConfigured() && profile["cloud"] == "yes"
			if id == "health" {
				out["photos"] = out[id] == true && profile["photo"] == "yes"
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		return out, tx.Commit()
	}
	if app == "" || (op != "export" && op != "delete") {
		return nil, missing
	}
	deleting := op == "delete"
	if deleting && (in.Confirmation != "DELETE "+in.Scope || in.From != "" || in.Through != "") {
		return nil, bad("Confirm the selected category")
	}
	start, end := time.Unix(0, 0), time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	if in.From != "" || in.Through != "" {
		var e, errorEnd error
		start, e = time.Parse("2006-01-02", in.From)
		end, errorEnd = time.Parse("2006-01-02", in.Through)
		if e != nil || errorEnd != nil || end.Before(start) {
			return nil, bad("Check the creation date range")
		}
		end = end.AddDate(0, 0, 1)
	}
	ctx := r.Context()
	key := sessionDigest(r)
	if key == "" {
		return nil, unauthenticated
	}
	if e := s.limit(ctx, "security:"+key, 24); e != nil {
		return nil, e
	}
	isolation := sql.LevelRepeatableRead
	if deleting {
		isolation = sql.LevelReadCommitted
	}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: isolation})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	session, e := s.appSession(ctx, tx, r, app)
	if e != nil {
		return nil, e
	}
	if e = session.check(); e != nil {
		return nil, e
	}
	// Some Daily records are protected by a second module PIN.
	if other := dailyScope(kinds[0]); app == "daily" && other != "daily" {
		parent, err := s.appSession(ctx, tx, r, other)
		if err != nil {
			return nil, err
		}
		if err = parent.check(); err != nil {
			return nil, err
		}
		if parent.Until.Before(session.Until) {
			session.Until = parent.Until
		}
	}
	a := appRequest{ctx, tx, session}
	var hash string
	if e = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1 AND active", a.ID).Scan(&hash); e != nil {
		return nil, e
	}
	if !passwordValid(in.CurrentPassword) || !s.matches(in.CurrentPassword, hash) {
		return nil, bad("Check your current password")
	}
	if e = s.verifyFactor(ctx, tx, a.ID, in.Code); e != nil {
		return nil, e
	}
	w.Header().Set("Cache-Control", "no-store")
	if deleting {
		count, e := privacyClear(a, in.Scope, kinds)
		if e != nil {
			return nil, e
		}
		if e = session.check(); e != nil {
			return nil, e
		}
		if e = securityAudit(ctx, tx, a.ID, "privacy-delete", key); e != nil {
			return nil, e
		}
		return fields{"deleted": count, "member": a.ID}, tx.Commit()
	}
	select {
	case privacyExports <- struct{}{}:
		defer func() { <-privacyExports }()
	default:
		return nil, problem{503, "Another private export is running. Try again shortly."}
	}
	// Do not finalize a ZIP until the entire snapshot and audit have succeeded.
	// A failed late read aborts the stream instead of appending a JSON error.
	stream := &privacyStream{w: w, session: session, scope: in.Scope}
	z := privacyArchive{zip.NewWriter(stream)}
	err := z.write(a, in.Scope, kinds, start, end, in.From == "")
	if err == nil {
		err = session.check()
	}
	if err == nil {
		err = securityAudit(ctx, tx, a.ID, "privacy-export", key)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err == nil {
		err = z.zip.Close()
	}
	if err != nil && stream.started {
		panic(http.ErrAbortHandler)
	}
	return nil, err
}

type privacyStream struct {
	w       http.ResponseWriter
	session appSession
	scope   string
	started bool
}

func (p *privacyStream) Write(b []byte) (int, error) {
	if err := p.session.check(); err != nil {
		return 0, err
	}
	if !p.started {
		p.w.Header().Set("Content-Type", "application/zip")
		p.w.Header().Set("Content-Disposition", "attachment; filename=lifeos-"+p.scope+".zip")
		p.started = true
	}
	_ = http.NewResponseController(p.w).SetWriteDeadline(time.Now().Add(90 * time.Second))
	return p.w.Write(b)
}

func (z privacyArchive) write(a appRequest, scope string, kinds []string, start, end time.Time, all bool) error {
	app, tx, ctx := a.App, a.tx, a.ctx
	if scope == "routes" {
		if err := z.routeData(a, start, end, all); err != nil {
			return err
		}
	}
	cursor := ""
	for {
		rows, err := tx.QueryContext(ctx, appItemQuery+" AND i.owner=$2 AND i.audience='private' AND i.kind=ANY($3) AND i.created>=$4 AND i.created<$5 AND i.id>$6 ORDER BY i.id LIMIT 12", app, a.ID, kinds, start, end, cursor)
		if err != nil {
			return err
		}
		var items []appItem
		for rows.Next() {
			x, err := a.readItem(rows)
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
			if err := a.check(); err != nil {
				return err
			}
			cursor = item.ID
			if err := z.extraMedia(a, item); err != nil {
				return err
			}
			if app == "diary" {
				var entry diaryEntry
				if err = json.Unmarshal(item.Data, &entry); err != nil {
					return err
				}
				var voice []string
				for _, file := range entry.Media {
					data, mime, err := diaryRead(a, file.ID)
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
					if err = z.add(fmt.Sprintf("attachments/%x.%s", []byte(file.ID), ext), data); err != nil {
						return err
					}
				}
				if len(voice) > 0 && entry.Transcript == "" {
					saved := []diaryEntry{entry}
					if err = diaryTranscripts(a, saved, voice); err != nil {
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
			if err = z.add(fmt.Sprintf("records/%x.json", []byte(item.ID)), data); err != nil {
				return err
			}
		}
		if len(items) < 12 {
			break
		}
	}
	return z.add("README.txt", []byte("LifeOS private "+scope+" export. Records are UTF-8 JSON. Attachments use the hexadecimal UTF-8 form of their media IDs (record IDs for progress photos and earlier voice notes). Raw PCM is 16 kHz mono signed 16-bit little endian. Route points use UTC epoch milliseconds. Saved place names are only in all-date downloads. Protect this unencrypted archive."))
}

package cinema

import (
	"context"
	"database/sql"
	"io"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	"net/http"
	"strconv"
	"time"
)

func providerText(ctx context.Context, src string, limit int64) ([]byte, error) {
	var raw []byte
	err := musicservice.PodcastRead(ctx, musicmodel.PodcastOrigin{URL: src}, http.Header{"User-Agent": {"LifeOS Cinema"}, "Accept": {"application/json, text/vtt, text/plain, */*"}}, func(r *http.Response) error {
		if r.StatusCode == 429 || r.StatusCode == 503 {
			delay := time.Hour
			if n, e := strconv.Atoi(r.Header.Get("Retry-After")); e == nil && n > 0 && n < 86400 {
				delay = max(delay, time.Duration(n)*time.Second)
			} else if until, e := http.ParseTime(r.Header.Get("Retry-After")); e == nil {
				delay = max(delay, time.Until(until))
			}
			cinemamodel.CaptionCooldown = time.Now().Add(delay)
			return cinemamodel.CatalogDown
		}
		if r.StatusCode != 200 || r.ContentLength > limit {
			return cinemamodel.CatalogDown
		}
		data, e := io.ReadAll(io.LimitReader(r.Body, limit+1))
		if e != nil || int64(len(data)) > limit {
			return cinemamodel.CatalogDown
		}
		raw = data
		return nil
	})
	return raw, err
}

func saveCaption(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, x *cinemamodel.CinemaTitle, c cinemamodel.CaptionData) error {
	if len(x.Metadata.Captions) >= 30 || len(c.Body) == 0 {
		return cinemamodel.CatalogDown
	}
	begin, e := CinemaBegin(ctx, tx, a, CinemaInput{Purpose: "captions", Size: int64(len(c.Body)), Fingerprint: "auto/" + platform.RandomID(), Metadata: cinemamodel.CinemaMeta{Age: x.Metadata.Age, Kind: "Extra", Language: c.Language, Title: cinemamodel.LanguageNames[c.Language] + " · " + c.Source}})
	if e != nil {
		return e
	}
	id := begin.(map[string]any)["id"].(string)
	for i := 0; i < len(c.Body); i += cinemamodel.CinemaChunk {
		if _, e = cinemamodel.CinemaWrite(ctx, tx, a, id, int64(i), c.Body[i:min(len(c.Body), i+cinemamodel.CinemaChunk)]); e != nil {
			return e
		}
	}
	if _, e = CinemaFinish(ctx, tx, a, CinemaInput{ID: id, Confirm: true}); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO cinema_attachments(parent,asset) VALUES($1,$2)", x.ID, id); e != nil {
		return e
	}
	x.Metadata.Captions = append(x.Metadata.Captions, id)
	return nil
}

func CaptionJob(s *platform.Server, ctx context.Context, owner, id string) (string, int, int, error) {
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return "", 0, 0, e
	}
	defer tx.Rollback()
	member, e := mediamodel.BackgroundMediaAccess(ctx, tx, owner, "cinema")
	if e != nil {
		return "private", 0, 1440, nil
	}
	a := mediamodel.YoutubeActor(member)
	x, e := cinemamodel.CinemaOne(ctx, tx, a, id, false)
	if e != nil || !x.Owned || x.State != "ready" || x.Purpose != "video" {
		return "private", 0, 1440, nil
	}
	q, slot, l, e := cinemamodel.ScreenLookup(ctx, tx, a, x)
	if e != nil {
		return "", 0, 0, e
	}
	opt := l.Options
	if !opt.Auto || q.Name == "" || slot.Estimate || platform.Env("LIFEOS_CINEMA_CATALOG", "on") == "off" {
		return "skipped", x.Version, 10080, nil
	}
	known, e := cinemamodel.KnownCaptions(ctx, tx, x)
	if e != nil {
		return "", 0, 0, e
	}
	if e = tx.Rollback(); e != nil {
		return "", 0, 0, e
	}
	want := cinemamodel.MissingCaptions(opt, known)
	if len(want) == 0 {
		return "ready", x.Version, 43200, nil
	}
	var found []cinemamodel.CaptionData
	var duration float64
	if opt.Embedded {
		tracks, seconds := cinemamodel.EmbeddedCaptions(s, ctx, x, want, opt)
		duration = seconds
		found = append(found, tracks...)
	}
	want = cinemamodel.MissingCaptions(opt, append(known, found...))
	if len(want) > 0 {
		match, err := cachedCatalog(s, ctx, owner, q)
		if err == nil && match.IMDb != "" {
			read := providerText
			if s.CatalogRead != nil {
				read = s.CatalogRead
			}
			found = append(found, cinemamodel.RemoteCaptions(ctx, read, match.IMDb, cinemamodel.MediaFingerprint(s, ctx, x), q, x, slot, opt, want, duration)...)
		}
	}
	want = cinemamodel.MissingCaptions(opt, append(known, found...))
	if len(want) > 0 && !opt.Embedded {
		tracks, _ := cinemamodel.EmbeddedCaptions(s, ctx, x, want, opt)
		found = append(found, tracks...)
	}
	if len(found) > 0 {
		write, e := s.Db.BeginTx(ctx, nil)
		if e != nil {
			return "", 0, 0, e
		}
		defer write.Rollback()
		if _, e = write.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951083)"); e != nil {
			return "", 0, 0, e
		}
		member, e = mediamodel.BackgroundMediaAccess(ctx, write, owner, "cinema")
		if e != nil {
			return "", 0, 0, e
		}
		a = mediamodel.YoutubeActor(member)
		current, e := cinemamodel.CinemaOne(ctx, write, a, id, true)
		if e != nil || !current.Owned || current.State != "ready" || current.Version != x.Version {
			return "", 0, 0, cinemamodel.CatalogDown
		}
		query, position, plan, e := cinemamodel.ScreenLookup(ctx, write, a, current)
		if e != nil || query != q || slot != position || plan.Revision != l.Revision {
			return "", 0, 0, cinemamodel.CatalogDown
		}
		for _, c := range found {
			if e = saveCaption(ctx, write, a, &current, c); e != nil {
				return "", 0, 0, e
			}
		}
		payload, e := cinemamodel.CinemaMetaBytes(a, id, current.Metadata)
		if e != nil {
			return "", 0, 0, e
		}
		// Attaching new tracks must not revoke existing playback tickets.
		if _, e = write.ExecContext(ctx, "UPDATE cinema_objects SET metadata=$2,version=version+1,changed=now() WHERE id=$1", id, payload); e != nil {
			return "", 0, 0, e
		}
		if e = write.Commit(); e != nil {
			return "", 0, 0, e
		}
		x.Version++
	}
	if len(cinemamodel.MissingCaptions(opt, append(known, found...))) > 0 {
		if !opt.Retry {
			return "unavailable", x.Version, 0, nil
		}
		return "waiting", x.Version, -1, nil
	}
	return "ready", x.Version, 43200, nil
}

func CinemaCaptionWorker(s *platform.Server, ctx context.Context) {
	if platform.Env("LIFEOS_CINEMA_CAPTIONS", "on") == "off" {
		return
	}
	tick := time.NewTicker(12 * time.Second)
	defer tick.Stop()
	scan := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if time.Now().After(scan) {
			_, e := s.Db.ExecContext(ctx, `INSERT INTO cinema_caption_jobs(item,revision)
       SELECT o.id,o.version FROM cinema_objects o LEFT JOIN cinema_caption_jobs j ON j.item=o.id
       WHERE o.purpose='video' AND o.state='ready' AND NOT o.concealed AND (j.item IS NULL OR (j.revision<>o.version AND j.state NOT IN ('working','queued')))
       ON CONFLICT(item) DO UPDATE SET due=now(),revision=excluded.revision,state='queued',attempts=0 WHERE cinema_caption_jobs.state NOT IN ('working','queued')`)
			if e != nil {
				continue
			}
			scan = time.Now().Add(45 * time.Second)
		}
		var id, owner string
		var tries, version int
		e := s.Db.QueryRowContext(ctx, `WITH task AS (SELECT j.item,o.owner,o.version FROM cinema_caption_jobs j JOIN cinema_objects o ON j.item=o.id WHERE NOT o.concealed AND o.state='ready' AND o.purpose='video' AND j.due<=now() ORDER BY j.due,o.created DESC FOR UPDATE OF j SKIP LOCKED LIMIT 1)
    UPDATE cinema_caption_jobs j SET state='working',due=now()+interval '12 minutes' FROM task WHERE j.item=task.item RETURNING j.item,task.owner,j.attempts,task.version`).Scan(&id, &owner, &tries, &version)
		if e != nil {
			continue
		}
		job, cancel := context.WithTimeout(ctx, 9*time.Minute)
		state, rev, minutes, err := CaptionJob(s, job, owner, id)
		cancel()
		if err != nil {
			state = "waiting"
			minutes = -1
		}
		if rev == 0 {
			rev = version
		}
		if minutes < 0 {
			minutes = min(10080, 30<<min(tries, 9))
		} else {
			tries = 0
		}
		_, _ = s.Db.ExecContext(ctx, `UPDATE cinema_caption_jobs SET state=$2,attempts=$3,checked=now(),revision=$4,due=CASE WHEN $5::int=0 THEN 'infinity'::timestamptz ELSE now()+($5::int)*interval '1 minute' END WHERE item=$1 AND state='working'`, id, state, tries+1, rev, minutes)
	}
}

package cinema

import (
	"context"
	"encoding/json"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	"strconv"
	"time"
)

func analyzeScreen(s *platform.Server, ctx context.Context, owner, id string, version int) {
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	member, err := mediamodel.BackgroundMediaAccess(ctx, tx, owner, "cinema")
	if err != nil {
		return
	}
	actor := mediamodel.YoutubeActor(member)
	x, err := cinemamodel.CinemaOne(ctx, tx, actor, id, false)
	if err != nil || !x.Owned || x.Version != version || x.State != "ready" {
		return
	}
	q, slot, _, err := cinemamodel.ScreenLookup(ctx, tx, actor, x)
	if err != nil {
		return
	}
	_ = tx.Rollback()
	series := ""
	if slot.Episode > 0 && q.Name != "" {
		series = platform.Digest(owner + "/" + q.Name + "/" + strconv.Itoa(slot.Season))
	}
	sample := cinemamodel.SampleScreen(s, ctx, x, slot.Episode)
	if ctx.Err() != nil {
		return
	}
	persist := func(key string, revision int, result cinemamodel.ScreenSample) {
		raw, e := json.Marshal(result)
		if e != nil {
			return
		}
		sealed, e := cinemamodel.CinemaCrypt(owner, false, "analysis/"+key, raw, true)
		if e != nil {
			return
		}
		_, _ = s.Db.ExecContext(ctx, `UPDATE cinema_analysis SET result=$1,series=$2,due=now()+interval '30 days' WHERE item=$3 AND revision=$4`, sealed, series, key, revision)
	}
	if series != "" {
		var key string
		var data []byte
		var revision int
		err = s.Db.QueryRowContext(ctx, `SELECT item,result,revision FROM cinema_analysis JOIN cinema_objects o ON item=o.id WHERE o.owner=$1 AND NOT o.concealed AND series=$2 AND item<>$3 AND result IS NOT NULL ORDER BY due DESC LIMIT 1`, owner, series, id).Scan(&key, &data, &revision)
		if err == nil {
			raw, e := cinemamodel.CinemaCrypt(owner, false, "analysis/"+key, data, false)
			var other cinemamodel.ScreenSample
			if e == nil && json.Unmarshal(raw, &other) == nil {
				cinemamodel.MatchSegments(&sample, other)
				if len(other.Findings.Skips) == 0 {
					cinemamodel.MatchSegments(&other, sample)
					persist(key, revision, other)
				}
			}
		}
	}
	persist(id, version, sample)
}

func CinemaAnalysisWorker(s *platform.Server, ctx context.Context) {
	if platform.Env("LIFEOS_CINEMA_ANALYSIS", "on") == "off" {
		return
	}
	tick := time.NewTicker(40 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		var id, owner string
		var version int
		e := s.Db.QueryRowContext(ctx, `WITH candidate AS (
 SELECT o.id,o.owner,o.version FROM cinema_objects o LEFT JOIN cinema_analysis a ON a.item=o.id
 WHERE NOT o.concealed AND o.purpose='video' AND o.state='ready' AND (a.item IS NULL OR a.due<=now() OR a.revision<>o.version)
 ORDER BY o.created DESC LIMIT 1 FOR UPDATE OF o SKIP LOCKED
 ), claim AS (INSERT INTO cinema_analysis(item,revision,due) SELECT id,version,now()+interval '1 day' FROM candidate
 ON CONFLICT(item) DO UPDATE SET revision=excluded.revision,due=excluded.due RETURNING item)
 SELECT id,owner,version FROM candidate JOIN claim ON item=id`).Scan(&id, &owner, &version)
		if e != nil {
			continue
		}
		job, cancel := context.WithTimeout(ctx, 3*time.Minute)
		analyzeScreen(s, job, owner, id, version)
		cancel()
	}
}

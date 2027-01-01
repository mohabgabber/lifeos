package records

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func storeRoute(a platform.AppRequest, points []dailymodel.RoutePoint) error {
	if len(points) == 0 || len(points) > 256 {
		return platform.Bad("Send 1–256 readings")
	}
	ordered, e := dailymodel.MergeTrail(nil, points, time.Now())
	if e != nil {
		return e
	}
	if ordered[len(ordered)-1].At-ordered[0].At > 7*dailymodel.RouteDay {
		return platform.Bad("Split history into weekly batches")
	}
	// A fresh writer ticket must never replay points from before an erasure.
	cutoff, err := profilemodel.PrivacyCutoff(a, "routes")
	if err != nil {
		return err
	}
	ordered = slices.DeleteFunc(ordered, func(p dailymodel.RoutePoint) bool { return p.At <= cutoff })
	if len(ordered) == 0 {
		return nil
	}
	for len(ordered) > 0 {
		day := ordered[0].At / dailymodel.RouteDay
		end := 1
		for end < len(ordered) && ordered[end].At/dailymodel.RouteDay == day {
			end++
		}
		prev, err := dailymodel.RouteChunk(a, day)
		if err != nil {
			return err
		}
		combined, err := dailymodel.MergeTrail(prev, ordered[:end], time.Now())
		if err != nil {
			return err
		}
		ordered = ordered[end:]
		if slices.Equal(prev, combined) {
			continue
		}
		raw, err := json.Marshal(combined)
		if err != nil {
			return err
		}
		encrypted, err := platform.AppSeal("daily", a.ID, "route/"+strconv.FormatInt(day, 10), raw, true)
		if err != nil {
			return err
		}
		if _, err = a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_route_day(member,day,payload) VALUES($1,$2,$3) ON CONFLICT(member,day) DO UPDATE SET payload=excluded.payload", a.ID, day, encrypted); err != nil {
			return err
		}
	}
	return dailymodel.BumpRoute(a)
}

func DailyJourney(a platform.AppRequest, r *http.Request) (any, error) {
	var in dailymodel.RouteInput
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if in.Op == "place-names" {
		places, _, err := dailymodel.RouteIndex(a)
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(places))
		for _, p := range places {
			names = append(names, p.Name)
		}
		return platform.Fields{"names": names}, nil
	}
	if in.Op == "history" {
		var places []dailymodel.SavedLocation
		var revision int64
		if in.End == 0 {
			var err error
			places, revision, err = dailymodel.RouteIndex(a)
			if err != nil {
				return nil, err
			}
			if in.Revision > 0 && revision == in.Revision {
				return platform.Fields{"unchanged": true}, nil
			}
		}
		// Keyset paging skips empty days. Never expose another member's data
		// or decrypt an unbounded history in a single request.
		if in.End < 0 {
			return nil, platform.Bad("Invalid route cursor")
		}
		before := in.End / dailymodel.RouteDay
		if in.End == 0 {
			before = time.Now().Add(5*time.Minute).UnixMilli()/dailymodel.RouteDay + 1
		}
		rows, err := a.Tx.QueryContext(a.Ctx, "SELECT day,payload FROM lifeos_route_day WHERE member=$1 AND day<$2 ORDER BY day DESC LIMIT 32", a.ID, before)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		points := []dailymodel.RoutePoint{}
		var next, oldest int64
		for i := 0; rows.Next(); i++ {
			if i == 31 {
				next = oldest * dailymodel.RouteDay
				break
			}
			var payload []byte
			if err := rows.Scan(&oldest, &payload); err != nil {
				return nil, err
			}
			batch, err := dailymodel.DecodeRouteDay(a.ID, oldest, payload)
			if err != nil {
				return nil, err
			}
			slices.Reverse(batch)
			points = append(points, batch...)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		slices.Reverse(points)
		return platform.Fields{"points": points, "next": next, "places": places, "revision": revision}, nil
	}
	if in.Op == "read" {
		if in.Start <= 0 || in.End <= in.Start || in.End-in.Start > 27*3600000 {
			return nil, platform.Bad("Choose a day")
		}
		points := []dailymodel.RoutePoint{}
		for day := in.Start / dailymodel.RouteDay; day <= (in.End-1)/dailymodel.RouteDay; day++ {
			prior, err := dailymodel.RouteChunk(a, day)
			if err != nil {
				return nil, err
			}
			for _, p := range prior {
				if p.At >= in.Start && p.At < in.End {
					points = append(points, p)
				}
			}
		}
		_, visits, e := WellbeingCalendar(a, []string{"place"}, false)
		if e != nil {
			return nil, e
		}
		return platform.Fields{"points": points, "places": commuteHistory(visits, in.Start, in.End)}, nil
	}
	if _, err := a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", a.ID); err != nil {
		return nil, err
	}
	switch in.Op {
	case "save-place", "remove-place":
		return dailymodel.EditLocation(a, in)
	case "clear":
		return platform.Done, dailymodel.ClearRoutes(a)
	case "grant":
		if in.Resume {
			if _, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_route_cleared WHERE member=$1", a.ID); err != nil {
				return nil, err
			}
		} else {
			var cleared bool
			if err := a.Tx.QueryRowContext(a.Ctx, "SELECT EXISTS(SELECT 1 FROM lifeos_route_cleared WHERE member=$1)", a.ID).Scan(&cleared); err != nil {
				return nil, err
			}
			if cleared {
				return platform.Fields{"paused": true}, nil
			}
		}
		token := platform.RandomID()
		_, err := a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_route_writer(session_key,proof) VALUES($1,$2) ON CONFLICT(session_key) DO UPDATE SET proof=excluded.proof", a.Session, platform.Digest("route/"+token))
		return platform.Fields{"ticket": token}, err
	case "stop":
		_, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_route_writer WHERE session_key=$1", a.Session)
		return platform.Done, err
	}
	return nil, platform.Bad("Unknown location action")
}

// A recording service holds a write-only grant. No Daily reads, deletes, or
// general session credentials are ever given to the Android job.
func RouteImport(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Route ")
	if !ok || len(token) != 43 {
		return nil, platform.Unauthenticated
	}
	var in struct {
		Points []dailymodel.RoutePoint `json:"points"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	proof := platform.Digest("route/" + token)
	base := platform.AppSession{App: "daily"}
	err = tx.QueryRowContext(ctx, "SELECT w.session_key,s.member,m.role FROM lifeos_route_writer w JOIN sessions s ON s.digest=w.session_key JOIN members m ON m.id=s.member WHERE w.proof=$1 AND s.expires>now() AND m.active FOR SHARE OF s,m", proof).Scan(&base.Session, &base.ID, &base.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platform.Unauthenticated
	}
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", base.ID); err != nil {
		return nil, err
	}
	var result int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM lifeos_route_writer WHERE proof=$1 FOR SHARE", proof).Scan(&result); err != nil {
		return nil, platform.Unauthenticated
	}
	g, err := s.AppPolicy(ctx, tx, base)
	if err != nil {
		return nil, err
	}
	if err = g.Check(); err != nil {
		return nil, err
	}
	if err = storeRoute(platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: g}, in.Points); err != nil {
		return nil, err
	}
	return platform.Done, tx.Commit()
}

func commuteHistory(visits []DailyRecord, start, end int64) []string {
	seen := map[string][]dailymodel.DailySpan{}
	trips := map[string][]float64{}
	slices.SortFunc(visits, func(x, y DailyRecord) int { return cmp.Compare(x.Start, y.Start) })
	var previous DailyRecord
	for _, v := range visits {
		if v.Kind != "place" || v.End <= v.Start || v.End < start-29*dailymodel.RouteDay || v.Start >= end || v.Title == "" {
			continue
		}
		seen[v.Title] = append(seen[v.Title], dailymodel.DailySpan{Start: v.Start, End: v.End})
		gap := v.Start - previous.End
		if previous.Title != "" && previous.Title != v.Title && gap >= 60000 && gap <= 120*60000 {
			trip := previous.Title + " → " + v.Title
			trips[trip] = append(trips[trip], float64(gap)/60000)
		}
		if v.End > previous.End {
			previous = v
		}
	}
	type visit struct {
		label string
		count int
	}
	var frequent []visit
	for name, spans := range seen {
		today := dailymodel.DailyMinutes(spans, start, end)
		if today < 1 && len(spans) < 2 {
			continue
		}
		frequent = append(frequent, visit{fmt.Sprintf("%s · %.0f min this day · %d visits in 30 days", name, today, len(spans)), len(spans)})
	}
	for name, meters := range trips {
		if len(meters) >= 2 {
			frequent = append(frequent, visit{fmt.Sprintf("%s · ~%.0f min between visits · %d trips", name, dailymodel.ObservedMedian(meters), len(meters)), len(meters)})
		}
	}
	slices.SortFunc(frequent, func(x, y visit) int {
		if x.count != y.count {
			return cmp.Compare(y.count, x.count)
		}
		return cmp.Compare(x.label, y.label)
	})
	lines := []string{}
	for _, v := range frequent[:min(10, len(frequent))] {
		lines = append(lines, v.label)
	}
	return lines
}

package main

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Coordinates have a separate consent and storage path. Existing place sharing
// continues to accept names and times only. Never include a trail in public views.
type routePoint struct {
	At       int64   `json:"at"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Accuracy float64 `json:"accuracy"`
}
type savedLocation struct {
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

type routeInput struct {
	Place    savedLocation `json:"place"`
	Revision int64         `json:"revision"`

	Op     string `json:"op"`
	Start  int64  `json:"start"`
	End    int64  `json:"end"`
	Resume bool   `json:"resume"`
}

func mergeTrail(current, added []routePoint, now time.Time) ([]routePoint, error) {
	byTime := make(map[int64]routePoint, len(current)+len(added))
	for _, p := range current {
		byTime[p.At] = p
	}
	for _, p := range added {
		if p.At <= 0 || p.At > now.Add(5*time.Minute).UnixMilli() || math.Abs(p.Lat) > 90 || math.Abs(p.Lon) > 180 || p.Accuracy < 0 || p.Accuracy > 100000 {
			return nil, bad("Invalid location reading")
		}
		byTime[p.At] = p
	}
	result := make([]routePoint, 0, len(byTime))
	for _, p := range byTime {
		result = append(result, p)
	}
	slices.SortFunc(result, func(a, b routePoint) int { return cmp.Compare(a.At, b.At) })
	return result, nil
}

const routeDay int64 = 86400000

func routeChunk(a appRequest, day int64) ([]routePoint, error) {
	var encrypted []byte
	err := a.tx.QueryRowContext(a.ctx, "SELECT payload FROM lifeos_route_day WHERE member=$1 AND day=$2", a.ID, day).Scan(&encrypted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeRouteDay(a.ID, day, encrypted)
}
func decodeRouteDay(member string, day int64, encrypted []byte) ([]routePoint, error) {
	raw, err := appSeal("daily", member, "route/"+strconv.FormatInt(day, 10), encrypted, false)
	if err != nil {
		return nil, err
	}
	var points []routePoint
	err = json.Unmarshal(raw, &points)
	return points, err
}
func storeRoute(a appRequest, points []routePoint) error {
	if len(points) == 0 || len(points) > 256 {
		return bad("Send 1–256 readings")
	}
	ordered, e := mergeTrail(nil, points, time.Now())
	if e != nil {
		return e
	}
	if ordered[len(ordered)-1].At-ordered[0].At > 7*routeDay {
		return bad("Split history into weekly batches")
	}
	// A fresh writer ticket must never replay points from before an erasure.
	cutoff, err := privacyCutoff(a, "routes")
	if err != nil {
		return err
	}
	ordered = slices.DeleteFunc(ordered, func(p routePoint) bool { return p.At <= cutoff })
	if len(ordered) == 0 {
		return nil
	}
	for len(ordered) > 0 {
		day := ordered[0].At / routeDay
		end := 1
		for end < len(ordered) && ordered[end].At/routeDay == day {
			end++
		}
		prev, err := routeChunk(a, day)
		if err != nil {
			return err
		}
		combined, err := mergeTrail(prev, ordered[:end], time.Now())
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
		encrypted, err := appSeal("daily", a.ID, "route/"+strconv.FormatInt(day, 10), raw, true)
		if err != nil {
			return err
		}
		if _, err = a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_route_day(member,day,payload) VALUES($1,$2,$3) ON CONFLICT(member,day) DO UPDATE SET payload=excluded.payload", a.ID, day, encrypted); err != nil {
			return err
		}
	}
	return bumpRoute(a)
}

func bumpRoute(a appRequest) error {
	_, err := a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_route_index(member) VALUES($1) ON CONFLICT(member) DO UPDATE SET revision=lifeos_route_index.revision+1", a.ID)
	return err
}

func routeIndex(a appRequest) ([]savedLocation, int64, error) {
	var payload []byte
	var revision int64
	places := []savedLocation{}
	err := a.tx.QueryRowContext(a.ctx, "SELECT revision,places FROM lifeos_route_index WHERE member=$1", a.ID).Scan(&revision, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return places, 0, nil
	}
	if err != nil || len(payload) == 0 {
		return places, revision, err
	}
	raw, err := appSeal("daily", a.ID, "named-places", payload, false)
	if err != nil {
		return nil, 0, err
	}
	err = json.Unmarshal(raw, &places)
	return places, revision, err
}

func editLocation(a appRequest, in routeInput) (any, error) {
	places, _, err := routeIndex(a)
	if err != nil {
		return nil, err
	}
	p := in.Place
	p.Name = strings.Join(strings.Fields(p.Name), " ")
	if p.Name == "" || len([]rune(p.Name)) > 48 || math.Abs(p.Lat) > 90 || math.Abs(p.Lon) > 180 {
		return nil, bad("Check the place name and location")
	}
	places = slices.DeleteFunc(places, func(q savedLocation) bool { return strings.EqualFold(q.Name, p.Name) })
	if in.Op == "save-place" {
		if len(places) >= 100 {
			return nil, bad("Remove an unused place first")
		}
		places = append(places, p)
	}
	raw, err := json.Marshal(places)
	if err != nil {
		return nil, err
	}
	sealed, err := appSeal("daily", a.ID, "named-places", raw, true)
	if err != nil {
		return nil, err
	}
	_, err = a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_route_index(member,places) VALUES ($1,$2) ON CONFLICT(member) DO UPDATE SET revision=lifeos_route_index.revision+1, places=excluded.places", a.ID, sealed)
	return fields{"places": places}, err
}

func clearRoutes(a appRequest) error {
	if _, err := a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_privacy_clear(member,scope) VALUES($1,'routes') ON CONFLICT(member,scope) DO UPDATE SET cleared=clock_timestamp()", a.ID); err != nil {
		return err
	}
	if err := bumpRoute(a); err != nil {
		return err
	}
	if _, err := a.tx.ExecContext(a.ctx, "UPDATE lifeos_route_index SET places=NULL WHERE member=$1", a.ID); err != nil {
		return err
	}
	if err := invalidateBriefs(a); err != nil {
		return err
	}
	if _, err := a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_route_cleared(member) VALUES($1) ON CONFLICT(member) DO UPDATE SET cleared_at=now()", a.ID); err != nil {
		return err
	}
	if _, err := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_route_writer WHERE session_key IN (SELECT digest FROM sessions WHERE member=$1)", a.ID); err != nil {
		return err
	}
	_, err := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_route_day WHERE member=$1", a.ID)
	return err
}
func dailyJourney(a appRequest, r *http.Request) (any, error) {
	var in routeInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Op == "place-names" {
		places, _, err := routeIndex(a)
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(places))
		for _, p := range places {
			names = append(names, p.Name)
		}
		return fields{"names": names}, nil
	}
	if in.Op == "history" {
		var places []savedLocation
		var revision int64
		if in.End == 0 {
			var err error
			places, revision, err = routeIndex(a)
			if err != nil {
				return nil, err
			}
			if in.Revision > 0 && revision == in.Revision {
				return fields{"unchanged": true}, nil
			}
		}
		// Keyset paging skips empty days. Never expose another member's data
		// or decrypt an unbounded history in a single request.
		if in.End < 0 {
			return nil, bad("Invalid route cursor")
		}
		before := in.End / routeDay
		if in.End == 0 {
			before = time.Now().Add(5*time.Minute).UnixMilli()/routeDay + 1
		}
		rows, err := a.tx.QueryContext(a.ctx, "SELECT day,payload FROM lifeos_route_day WHERE member=$1 AND day<$2 ORDER BY day DESC LIMIT 32", a.ID, before)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		points := []routePoint{}
		var next, oldest int64
		for i := 0; rows.Next(); i++ {
			if i == 31 {
				next = oldest * routeDay
				break
			}
			var payload []byte
			if err := rows.Scan(&oldest, &payload); err != nil {
				return nil, err
			}
			batch, err := decodeRouteDay(a.ID, oldest, payload)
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
		return fields{"points": points, "next": next, "places": places, "revision": revision}, nil
	}
	if in.Op == "read" {
		if in.Start <= 0 || in.End <= in.Start || in.End-in.Start > 27*3600000 {
			return nil, bad("Choose a day")
		}
		points := []routePoint{}
		for day := in.Start / routeDay; day <= (in.End-1)/routeDay; day++ {
			prior, err := routeChunk(a, day)
			if err != nil {
				return nil, err
			}
			for _, p := range prior {
				if p.At >= in.Start && p.At < in.End {
					points = append(points, p)
				}
			}
		}
		_, visits, e := wellbeingCalendar(a, []string{"place"}, false)
		if e != nil {
			return nil, e
		}
		return fields{"points": points, "places": commuteHistory(visits, in.Start, in.End)}, nil
	}
	if _, err := a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", a.ID); err != nil {
		return nil, err
	}
	switch in.Op {
	case "save-place", "remove-place":
		return editLocation(a, in)
	case "clear":
		return done, clearRoutes(a)
	case "grant":
		if in.Resume {
			if _, err := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_route_cleared WHERE member=$1", a.ID); err != nil {
				return nil, err
			}
		} else {
			var cleared bool
			if err := a.tx.QueryRowContext(a.ctx, "SELECT EXISTS(SELECT 1 FROM lifeos_route_cleared WHERE member=$1)", a.ID).Scan(&cleared); err != nil {
				return nil, err
			}
			if cleared {
				return fields{"paused": true}, nil
			}
		}
		token := randomID()
		_, err := a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_route_writer(session_key,proof) VALUES($1,$2) ON CONFLICT(session_key) DO UPDATE SET proof=excluded.proof", a.Session, digest("route/"+token))
		return fields{"ticket": token}, err
	case "stop":
		_, err := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_route_writer WHERE session_key=$1", a.Session)
		return done, err
	}
	return nil, bad("Unknown location action")
}

// A recording service holds a write-only grant. No Daily reads, deletes, or
// general session credentials are ever given to the Android job.
func (s *server) routeImport(_ http.ResponseWriter, r *http.Request) (any, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Route ")
	if !ok || len(token) != 43 {
		return nil, unauthenticated
	}
	var in struct {
		Points []routePoint `json:"points"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	proof := digest("route/" + token)
	base := appSession{App: "daily"}
	err = tx.QueryRowContext(ctx, "SELECT w.session_key,s.member,m.role FROM lifeos_route_writer w JOIN sessions s ON s.digest=w.session_key JOIN members m ON m.id=s.member WHERE w.proof=$1 AND s.expires>now() AND m.active FOR SHARE OF s,m", proof).Scan(&base.Session, &base.ID, &base.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, unauthenticated
	}
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", base.ID); err != nil {
		return nil, err
	}
	var result int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM lifeos_route_writer WHERE proof=$1 FOR SHARE", proof).Scan(&result); err != nil {
		return nil, unauthenticated
	}
	g, err := s.appPolicy(ctx, tx, base)
	if err != nil {
		return nil, err
	}
	if err = g.check(); err != nil {
		return nil, err
	}
	if err = storeRoute(appRequest{ctx, tx, g}, in.Points); err != nil {
		return nil, err
	}
	return done, tx.Commit()
}

func commuteHistory(visits []dailyRecord, start, end int64) []string {
	seen := map[string][]dailySpan{}
	trips := map[string][]float64{}
	slices.SortFunc(visits, func(x, y dailyRecord) int { return cmp.Compare(x.Start, y.Start) })
	var previous dailyRecord
	for _, v := range visits {
		if v.Kind != "place" || v.End <= v.Start || v.End < start-29*routeDay || v.Start >= end || v.Title == "" {
			continue
		}
		seen[v.Title] = append(seen[v.Title], dailySpan{Start: v.Start, End: v.End})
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
		today := dailyMinutes(spans, start, end)
		if today < 1 && len(spans) < 2 {
			continue
		}
		frequent = append(frequent, visit{fmt.Sprintf("%s · %.0f min this day · %d visits in 30 days", name, today, len(spans)), len(spans)})
	}
	for name, meters := range trips {
		if len(meters) >= 2 {
			frequent = append(frequent, visit{fmt.Sprintf("%s · ~%.0f min between visits · %d trips", name, observedMedian(meters), len(meters)), len(meters)})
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

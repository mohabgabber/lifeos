package model

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/platform"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Coordinates have a separate consent and storage path. Existing place sharing
// continues to accept names and times only. Never include a trail in public views.
type RoutePoint struct {
	At       int64   `json:"at"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Accuracy float64 `json:"accuracy"`
}

type SavedLocation struct {
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

type RouteInput struct {
	Place    SavedLocation `json:"place"`
	Revision int64         `json:"revision"`

	Op     string `json:"op"`
	Start  int64  `json:"start"`
	End    int64  `json:"end"`
	Resume bool   `json:"resume"`
}

func MergeTrail(current, added []RoutePoint, now time.Time) ([]RoutePoint, error) {
	byTime := make(map[int64]RoutePoint, len(current)+len(added))
	for _, p := range current {
		byTime[p.At] = p
	}
	for _, p := range added {
		if p.At <= 0 || p.At > now.Add(5*time.Minute).UnixMilli() || math.Abs(p.Lat) > 90 || math.Abs(p.Lon) > 180 || p.Accuracy < 0 || p.Accuracy > 100000 {
			return nil, platform.Bad("Invalid location reading")
		}
		byTime[p.At] = p
	}
	result := make([]RoutePoint, 0, len(byTime))
	for _, p := range byTime {
		result = append(result, p)
	}
	slices.SortFunc(result, func(a, b RoutePoint) int { return cmp.Compare(a.At, b.At) })
	return result, nil
}

const RouteDay int64 = 86400000

func RouteChunk(a platform.AppRequest, day int64) ([]RoutePoint, error) {
	var encrypted []byte
	err := a.Tx.QueryRowContext(a.Ctx, "SELECT payload FROM lifeos_route_day WHERE member=$1 AND day=$2", a.ID, day).Scan(&encrypted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return DecodeRouteDay(a.ID, day, encrypted)
}

func DecodeRouteDay(member string, day int64, encrypted []byte) ([]RoutePoint, error) {
	raw, err := platform.AppSeal("daily", member, "route/"+strconv.FormatInt(day, 10), encrypted, false)
	if err != nil {
		return nil, err
	}
	var points []RoutePoint
	err = json.Unmarshal(raw, &points)
	return points, err
}

func BumpRoute(a platform.AppRequest) error {
	_, err := a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_route_index(member) VALUES($1) ON CONFLICT(member) DO UPDATE SET revision=lifeos_route_index.revision+1", a.ID)
	return err
}

func RouteIndex(a platform.AppRequest) ([]SavedLocation, int64, error) {
	var payload []byte
	var revision int64
	places := []SavedLocation{}
	err := a.Tx.QueryRowContext(a.Ctx, "SELECT revision,places FROM lifeos_route_index WHERE member=$1", a.ID).Scan(&revision, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return places, 0, nil
	}
	if err != nil || len(payload) == 0 {
		return places, revision, err
	}
	raw, err := platform.AppSeal("daily", a.ID, "named-places", payload, false)
	if err != nil {
		return nil, 0, err
	}
	err = json.Unmarshal(raw, &places)
	return places, revision, err
}

func EditLocation(a platform.AppRequest, in RouteInput) (any, error) {
	places, _, err := RouteIndex(a)
	if err != nil {
		return nil, err
	}
	p := in.Place
	p.Name = strings.Join(strings.Fields(p.Name), " ")
	if p.Name == "" || len([]rune(p.Name)) > 48 || math.Abs(p.Lat) > 90 || math.Abs(p.Lon) > 180 {
		return nil, platform.Bad("Check the place name and location")
	}
	places = slices.DeleteFunc(places, func(q SavedLocation) bool { return strings.EqualFold(q.Name, p.Name) })
	if in.Op == "save-place" {
		if len(places) >= 100 {
			return nil, platform.Bad("Remove an unused place first")
		}
		places = append(places, p)
	}
	raw, err := json.Marshal(places)
	if err != nil {
		return nil, err
	}
	sealed, err := platform.AppSeal("daily", a.ID, "named-places", raw, true)
	if err != nil {
		return nil, err
	}
	_, err = a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_route_index(member,places) VALUES ($1,$2) ON CONFLICT(member) DO UPDATE SET revision=lifeos_route_index.revision+1, places=excluded.places", a.ID, sealed)
	return platform.Fields{"places": places}, err
}

func ClearRoutes(a platform.AppRequest) error {
	if _, err := a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_privacy_clear(member,scope) VALUES($1,'routes') ON CONFLICT(member,scope) DO UPDATE SET cleared=clock_timestamp()", a.ID); err != nil {
		return err
	}
	if err := BumpRoute(a); err != nil {
		return err
	}
	if _, err := a.Tx.ExecContext(a.Ctx, "UPDATE lifeos_route_index SET places=NULL WHERE member=$1", a.ID); err != nil {
		return err
	}
	if err := InvalidateBriefs(a); err != nil {
		return err
	}
	if _, err := a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_route_cleared(member) VALUES($1) ON CONFLICT(member) DO UPDATE SET cleared_at=now()", a.ID); err != nil {
		return err
	}
	if _, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_route_writer WHERE session_key IN (SELECT digest FROM sessions WHERE member=$1)", a.ID); err != nil {
		return err
	}
	_, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_route_day WHERE member=$1", a.ID)
	return err
}

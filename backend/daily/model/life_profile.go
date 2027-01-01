package model

import (
	"lifeos/backend/internal/platform"
	"math"
)

// Cross-app profile queries are read-only. Do not acquire another app's
// personal-row lock while the caller's progress row is locked.
func LifePrivate(a platform.AppRequest, kind string, visit func(platform.AppItem) error) error {
	rows, e := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind=$3 AND i.audience='private' ORDER BY i.changed DESC LIMIT 500", a.App, a.ID, kind)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		x, e := a.ReadItem(rows)
		if e != nil {
			return e
		}
		if e = visit(x); e != nil {
			return e
		}
	}
	return rows.Err()
}

func LifeDistance(points []RoutePoint) float64 {
	const rad = math.Pi / 180
	sum := 0.
	for i := 1; i < len(points); i++ {
		p, q := points[i-1], points[i]
		if q.At <= p.At || q.At-p.At > 30*60000 || p.Accuracy > 150 || q.Accuracy > 150 {
			continue
		}
		lat, lon := (p.Lat-q.Lat)*rad/2, (p.Lon-q.Lon)*rad/2
		km := 12742 * math.Asin(math.Min(1, math.Sqrt(math.Sin(lat)*math.Sin(lat)+math.Cos(p.Lat*rad)*math.Cos(q.Lat*rad)*math.Sin(lon)*math.Sin(lon))))
		if km*3600000/float64(q.At-p.At) < 350 {
			sum += km
		}
	}
	return sum
}

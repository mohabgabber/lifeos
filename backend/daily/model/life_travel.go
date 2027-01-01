package model

// Keep the raw trail inside this request. When zoomed out only retain a small
// polyline for each local day; opening a day returns higher-resolution points.
func LifeSample(points []RoutePoint, n int) []RoutePoint {
	if len(points) <= n {
		return points
	}
	small := make([]RoutePoint, n)
	for i := range small {
		small[i] = points[i*(len(points)-1)/(n-1)]
	}
	return small
}

func LifeTravelStats(points []RoutePoint) (minutes, gaps int) {
	var duration int64
	for i := 1; i < len(points); i++ {
		p, q := points[i-1], points[i]
		dt := q.At - p.At
		if dt <= 0 {
			continue
		}
		if dt > 30*60000 || q.Accuracy > 150 || p.Accuracy > 150 {
			gaps++
			continue
		}
		duration += dt
	}
	return int(duration / 60000), gaps
}

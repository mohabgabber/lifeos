package records

import (
	"fmt"
	"math"
	"math/bits"
	"strings"
	"time"
)

// Keep the original private records for export. Merge only in reports.
// Android snapshots may overlap, so retain the most complete one as before.
// PC imports have stable per-installation, per-day IDs.
func CombineDeviceUsage(input []DailyRecord, zone *time.Location) []DailyRecord {
	result := make([]DailyRecord, 0, len(input))
	type group struct {
		phone DailyRecord
		pcs   []DailyRecord
	}
	days := map[int64]*group{}
	for _, r := range input {
		if r.Kind != "usage" {
			result = append(result, r)
			continue
		}
		t := time.UnixMilli(r.Start).In(zone)
		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, zone).UnixMilli()
		if days[day] == nil {
			days[day] = &group{}
		}
		g := days[day]
		if r.Source == "Windows" {
			g.pcs = append(g.pcs, r)
		} else if g.phone.Kind == "" || g.phone.Value < r.Value {
			g.phone = r
		}
	}
	for day, g := range days {
		if len(g.pcs) == 0 {
			result = append(result, g.phone)
			continue
		}
		r := g.pcs[0]
		all := g.pcs
		if g.phone.Kind != "" {
			r = g.phone
			r.Source = "Android + Windows"
			all = append(all, g.phone)
		}
		r.Values = map[string]float64{}
		r.Value = 0
		var greatest, overlap float64
		slots := map[int64]uint64{}
		precise := true
		for _, x := range all {
			if x.Source == "Windows" {
				r.Values["pcScreen"] += x.Value
			} else {
				r.Values["phoneScreen"] = x.Value
			}
			r.Value += x.Value
			r.Start = min(r.Start, x.Start)
			r.End = max(r.End, x.End)
			greatest = max(greatest, x.Value)
			seen := false
			for key, n := range x.Values {
				if strings.HasPrefix(key, "slot:") {
					var index int
					if _, e := fmt.Sscanf(key, "slot:%d", &index); e != nil || index < 0 || index > 180 || n < 0 || n >= (1<<36) {
						continue
					}
					start := x.Start/15000 + int64(index)*36
					for mask := uint64(n); mask != 0; mask &= mask - 1 {
						tick := start + int64(bits.TrailingZeros64(mask))
						if tick*15000 >= x.End {
							continue
						}
						if slots[tick] != 0 {
							overlap += 0.25
						}
						slots[tick] = 1
					}
					seen = true
				} else if key == "longest" {
					r.Values[key] = max(r.Values[key], n)
				} else {
					r.Values[key] += n
				}
			}
			if !seen {
				precise = false
			}
		}
		// Legacy samples without activity masks can only be estimated. The
		// combined time cannot exceed either the observed span or this local
		// day's length (which can vary across DST).
		start := time.UnixMilli(day).In(zone)
		span := float64(min(r.End, start.AddDate(0, 0, 1).UnixMilli())-r.Start) / 60000
		r.Value = math.Max(greatest, math.Min(span, r.Value-overlap))
		if precise && len(all) > 1 {
			r.Values["overlap"] = r.Values["pcScreen"] + r.Values["phoneScreen"] - r.Value
		}
		result = append(result, r)
	}
	return result
}

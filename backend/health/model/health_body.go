package model

import (
	"lifeos/backend/internal/platform"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var measureValue = regexp.MustCompile("^[0-9]+(?:[.,][0-9]+)?")

func BodySummary(rows []HealthRow, p map[string]string, changed, now time.Time) platform.Fields {
	data := platform.Fields{}
	for k, unit := range map[string]string{"weight": "kg", "height": "cm"} {
		raw := strings.TrimSpace(strings.ToLower(p[k]))
		prefix := measureValue.FindString(raw)
		if suffix := strings.TrimSpace(strings.TrimPrefix(raw, prefix)); suffix == "" || suffix == unit {
			if value, err := strconv.ParseFloat(strings.ReplaceAll(prefix, ",", "."), 64); err == nil && value > 0 {
				data[k] = value
				data[k+"Source"] = "Profile"
			}
		}
	}
	latest := map[string]time.Time{}
	for _, x := range rows {
		v := x.Entry
		if v.At.After(now) || v.Value <= 0 {
			continue
		}
		k := v.Type
		if k == "measurement" && strings.EqualFold(strings.TrimSpace(v.Name), "height") {
			k = "height"
		}
		if k != "height" && k != "weight" || !v.At.After(latest[k]) {
			continue
		}
		latest[k] = v.At
		data[k] = v.Value
		data[k+"Source"] = v.At.Format(time.DateOnly)
	}
	return data
}

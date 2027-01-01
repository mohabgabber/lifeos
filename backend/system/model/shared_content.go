package model

import (
	"bytes"
	"encoding/json"
	"image"
	"lifeos/backend/internal/platform"
	profileservice "lifeos/backend/profile/service"
	"strings"
	"time"
)

func MemberLocalTime(a platform.AppRequest) (profileservice.Preferences, *time.Location) {
	var p profileservice.Preferences
	var raw []byte
	if a.Tx.QueryRowContext(a.Ctx, "SELECT body FROM lifeos_preferences WHERE member=$1", a.ID).Scan(&raw) == nil {
		_ = json.Unmarshal(raw, &p)
	} else {
		p.Notifications = true
	}
	zone, e := time.LoadLocation(p.TimeZone)
	if e != nil || zone == nil {
		zone = time.UTC
	}
	return p, zone
}

func QuietHoursActive(now time.Time, p profileservice.Preferences) bool {
	hm := now.Format("15:04")
	lo, hi := p.QuietFrom, p.QuietTo
	return lo < hi && hm >= lo && hm < hi || lo > hi && (hm >= lo || hm < hi)
}

func FirstTextValue(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func TrimTextLimit(s string, limit int) string {
	if len(s) > limit {
		s = strings.ToValidUTF8(s[:limit], "")
	}
	return strings.TrimSpace(s)
}

func ValidLessonImage(data []byte) bool {
	if len(data) == 0 || len(data) > 12<<20 {
		return false
	}
	info, _, err := image.DecodeConfig(bytes.NewReader(data))
	return err == nil && info.Width > 0 && info.Height > 0 && int64(info.Width)*int64(info.Height) <= 24000000
}

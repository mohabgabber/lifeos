package activity

import (
	profilemodel "lifeos/backend/profile/model"
	"testing"
	"time"
)

func TestNoticeRouting(t *testing.T) {
	p := noticeContext{Device: "Windows"}
	if !noticeSilent(p, "Android", "stories", profilemodel.NotificationRule{}, false) || noticeSilent(p, "Windows", "stories", profilemodel.NotificationRule{}, false) {
		t.Fatal("attention not routed to desktop")
	}
	if noticeSilent(p, "Android", "stories", profilemodel.NotificationRule{Android: true}, true) {
		t.Fatal("routed to a disabled channel")
	}
	p.BusyUntil = time.Now().Add(time.Hour)
	if !noticeSilent(p, "Windows", "stories", profilemodel.NotificationRule{}, false) || noticeSilent(p, "Windows", "shield-outage", profilemodel.NotificationRule{}, false) {
		t.Fatal("incorrect focus delivery")
	}
	p.Quiet = true
	if !noticeSilent(p, "Windows", "shield-outage", profilemodel.NotificationRule{}, false) {
		t.Fatal("quiet hours ignored")
	}
}

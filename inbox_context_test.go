package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNoticeRouting(t *testing.T) {
	p := noticeContext{Device: "Windows"}
	if !noticeSilent(p, "Android", "stories", notificationRule{}, false) || noticeSilent(p, "Windows", "stories", notificationRule{}, false) {
		t.Fatal("attention not routed to desktop")
	}
	if noticeSilent(p, "Android", "stories", notificationRule{Android: true}, true) {
		t.Fatal("routed to a disabled channel")
	}
	p.BusyUntil = time.Now().Add(time.Hour)
	if !noticeSilent(p, "Windows", "stories", notificationRule{}, false) || noticeSilent(p, "Windows", "shield-outage", notificationRule{}, false) {
		t.Fatal("incorrect focus delivery")
	}
	p.Quiet = true
	if !noticeSilent(p, "Windows", "shield-outage", notificationRule{}, false) {
		t.Fatal("quiet hours ignored")
	}
}
func TestInboxSnoozeScope(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	var id int64
	if err := db.QueryRow("INSERT INTO lifeos_notice(member,app,event,subject) VALUES('one','daily','daily-reminder','test') RETURNING id").Scan(&id); err != nil {
		t.Fatal(err)
	}
	send := func(user, action string) []wallItem {
		t.Helper()
		b, _ := json.Marshal(fields{"action": action, "compact": true, "smart": true, "id": id, "until": time.Now().Add(time.Hour).UnixMilli()})
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/v1/inbox", bytes.NewReader(b))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+user)
		api.ServeHTTP(w, r)
		var v struct{ Items []wallItem }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatalf("status %d %s", w.Code, w.Body.String())
		}
		return v.Items
	}
	send("two", "snooze")
	if x := send("one", "open"); len(x) != 1 || x[0].Group != "routine" {
		t.Fatal("another member snoozed this reminder", x)
	}
	if x := send("one", "snooze"); len(x) != 0 {
		t.Fatal("snoozed reminder visible")
	}
	if _, e := db.Exec("UPDATE lifeos_notice SET snoozed_until=now()-interval '2 minutes' WHERE id=$1", id); e != nil {
		t.Fatal(e)
	}
	if x := send("one", "list"); len(x) != 1 || x[0].Seen {
		t.Fatal("reminder did not return as unread", x)
	}
}

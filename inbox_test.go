package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestInboxOpen(t *testing.T) {
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	if _, err := db.Exec("INSERT INTO lifeos_notice(member,app,event,subject) VALUES('one','daily','daily-summary','private1'),('one','daily','daily-summary','private2'),('two','daily','daily-summary','private3')"); err != nil {
		t.Fatal(err)
	}
	call := func(user, action string, id int64) []wallItem {
		t.Helper()
		body, _ := json.Marshal(fields{"action": action, "compact": true, "id": id})
		req := httptest.NewRequest("POST", "/api/v1/inbox", strings.NewReader(string(body)))
		req.Header.Set("X-Ledger", "1")
		req.Header.Set("Authorization", "Bearer "+user)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		var data struct{ Items []wallItem }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || strings.Contains(w.Body.String(), "private") {
			t.Fatalf("inbox %d %s", w.Code, w.Body.String())
		}
		return data.Items
	}
	if rows := call("one", "list", 0); len(rows) != 1 || rows[0].Count != 2 || rows[0].Seen {
		t.Fatal("poll should group, without reading")
	}
	rows := call("one", "open", 0)
	if len(rows) != 1 || !rows[0].Seen || !call("one", "list", 0)[0].Seen || call("two", "list", 0)[0].Seen {
		t.Fatal("incorrect acknowledgement scope")
	}
	if _, err := db.Exec("INSERT INTO lifeos_notice(member,app,event,subject) VALUES('one','daily','daily-summary','private4')"); err != nil {
		t.Fatal(err)
	}
	if result := call("one", "dismiss", rows[0].ID); len(result) != 1 || result[0].Count != 1 || result[0].Seen {
		t.Fatal("dismissed newer activity")
	}
}

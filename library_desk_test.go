package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDeskChildResolution(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 1)}
	api := s.handler()
	insert := func(id, kind, body string) {
		t.Helper()
		raw, e := appSeal("learning", "one", "item/"+id+"/"+kind, []byte(body), true)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec("INSERT INTO lifeos_item(app,owner,id,kind,payload) VALUES ('learning','one',$1,$2,$3)", id, kind, raw); e != nil {
			t.Fatal(e)
		}
	}
	insert("current", "snapshot", `{"course":{"lessons":[{"id":"lesson7","title":"Weather","text":"Parhelion"}]}}`)
	insert("old", "snapshot", `{"course":{"lessons":[{"id":"lesson3","title":"Old","text":"Parhelion"}]}}`)
	insert("weather", "course", `{"title":"Atlas","snapshot":"current","lessons":1}`)
	call := func(actor string, in fields) []fields {
		t.Helper()
		b, e := json.Marshal(in)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest("POST", "/api/v1/library-desk", bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		var d struct{ Hits []fields }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &d) != nil {
			t.Fatalf("desk %d: %.120s", w.Code, w.Body.String())
		}
		return d.Hits
	}
	indexPage := func(token, known string) fields {
		raw, _ := json.Marshal(fields{"mode": "index", "query": known, "app": "learning"})
		req := httptest.NewRequest("POST", "/api/v1/library-desk", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Ledger", "1")
		response := httptest.NewRecorder()
		api.ServeHTTP(response, req)
		var payload fields
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &payload) != nil {
			t.Fatalf("index returned %d: %.120s", response.Code, response.Body.String())
		}
		return payload
	}
	page := indexPage("one", "")
	if page["rows"] == nil || len(page["rows"].([]any)) != 2 || page["expires"] == nil {
		t.Fatal("index must contain the live course and lesson only", page)
	}
	hash := page["revision"].(string)
	if indexPage("one", hash)["rows"] != nil {
		t.Fatal("unchanged page re-sent")
	}
	if other := indexPage("two", hash); other["rows"] != nil && len(other["rows"].([]any)) > 0 {
		t.Fatal("cross-account index")
	}
	search := fields{"mode": "search", "query": "parhelion"}
	hits := call("one", search)
	if len(hits) != 1 || hits[0]["archive"] != "lesson7" || hits[0]["id"] != "weather" || hits[0]["ref"] != "weather#lesson7" {
		t.Fatal(hits)
	}
	if len(call("two", search)) != 0 {
		t.Fatal("leaked private lessons")
	}
	call("one", fields{"mode": "bookmark", "app": "learning", "id": hits[0]["ref"], "tags": "Later"})
	saved := fields{"mode": "saved", "query": "later"}
	if len(call("one", saved)) != 1 || len(call("two", saved)) != 0 {
		t.Fatal("bookmark scope")
	}
	if _, e := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('one','learning','fixture')"); e != nil {
		t.Fatal(e)
	}
	if denied := indexPage("one", hash); denied["denied"] != true || denied["revision"] != nil {
		t.Fatal("index must check the lock before evaluating the page hash")
	}
	if len(call("one", saved)) != 0 || len(call("one", search)) != 0 {
		t.Fatal("showed protected course")
	}
}
func TestDeskPrivateNotes(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 1)}
	api := s.handler()
	const id = "ca33f4c7-c1d7-4ab2-aa46-035dfeab6947"
	raw, err := appSeal("notes", "one", "item/"+id+"/note", []byte(`{"title":"Nightfall","tags":["Northern"],"body":"Field log\nAn aurora above the bay."}`), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO lifeos_item(app,owner,id,kind,audience,payload) VALUES ('notes','one',$1,'note','private',$2)", id, raw); err != nil {
		t.Fatal(err)
	}
	search := func(actor, term, scope string) []fields {
		t.Helper()
		body, err := json.Marshal(fields{"mode": "search", "query": term, "scope": scope})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/v1/library-desk", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		var out struct{ Hits []fields }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("desk %d: %.120s", w.Code, w.Body.String())
		}
		return out.Hits
	}
	for _, term := range []string{"nightfall", "AURORA", "#northern"} {
		hits := search("one", term, "")
		if len(hits) != 0 {
			t.Fatalf("retired notes appeared for %q: %v", term, hits)
		}
	}
	if len(search("two", "aurora", "")) != 0 || len(search("one", "aurora", "academy")) != 0 {
		t.Fatal("note escaped its private search scope")
	}
	if _, err = db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('one','notes','fixture')"); err != nil {
		t.Fatal(err)
	}
	if len(search("one", "aurora", "")) != 0 {
		t.Fatal("showed protected note")
	}
}

func TestDeskReaderPositions(t *testing.T) {
	for _, test := range []struct {
		lesson bool
		want   int
	}{{true, 1}, {false, 3}} {
		hit := fields{}
		deskMatch(hit, "🌊\r\nA wave\r\n  \r\nA Parhelion.", "parhelion", test.lesson)
		if hit["position"] != test.want || hit["snippet"] != "🌊 A wave A Parhelion." {
			t.Fatalf("unexpected passage %#v", hit)
		}
	}
	metadataOnly := fields{}
	deskMatch(metadataOnly, "Body", "title", false)
	if len(metadataOnly) != 0 {
		t.Fatalf("metadata match moved the reader: %#v", metadataOnly)
	}
}

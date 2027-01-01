package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMindClock(t *testing.T) {
	state := defaultFocus()
	const start = int64(50000)
	const min = int64(60000)
	apply := func(cmd string, when int64) {
		t.Helper()
		if err := state.change(mindInput{Command: cmd, Plan: state.Plan}, when, "tablet"); err != nil {
			t.Fatal(err)
		}
	}
	apply("alerts", start)
	apply("start", start)
	if state.End != start+20*min || state.Session == "" || state.Plan.Rest != 10 {
		t.Fatal(state)
	}
	apply("pause", start+min)
	if state.advance(start+200*min, false) {
		t.Fatal("paused timer moved")
	}
	apply("resume", start+201*min)
	if state.End != start+220*min || state.Paused != 200*min {
		t.Fatal(state)
	}
	state.advance(state.End, false)
	if state.Phase != "break" || len(state.History) != 1 || state.claim("phone", state.Start) || !state.claim("tablet", state.Start) || state.claim("tablet", state.Start) {
		t.Fatal("alert not unique")
	}
	apply("skip", state.Start)
	if state.Phase != "focus" || state.Round != 2 {
		t.Fatal(state)
	}
	raw, _ := json.Marshal(state)
	var restored focusState
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	restored.advance(restored.Start+80*min, false)
	if restored.Phase != "long break" || restored.End-restored.Start != 20*min || len(restored.History) != 4 {
		t.Fatal(restored)
	}
	end := restored.End
	if !restored.advance(end, false) || restored.advance(end, false) || len(restored.History) != 4 || restored.Phase != "finished" || restored.claim("tablet", end+100000) {
		t.Fatal("sleep or duplicate completion")
	}
	apply("skip", state.Start)
	if len(state.History) != 1 {
		t.Fatal("skip credited work")
	}
	apply("reset", state.Start)
	if state.Phase != "ready" || len(state.History) != 1 || state.Session != "" {
		t.Fatal(state)
	}
}

func TestMindPrivateScopes(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	do := func(user, path string, body any, status int) fields {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/api/v1/"+path, bytes.NewReader(raw))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+user)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s expected %d got %d", path, status, w.Code)
		}
		var data fields
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	empty := fields{}
	entry := mindRecord{Kind: "Reflection", Text: "private fixture", At: time.Now().UnixMilli()}
	do("one", "mind/save", fields{"entry": entry}, 400)
	log := do("one", "mind-journal/save", fields{"entry": entry}, 200)
	for _, q := range [][2]string{{"one", "mind/list"}, {"two", "mind-journal/list"}} {
		if len(do(q[0], q[1], empty, 200)["items"].([]any)) > 0 {
			t.Fatal("private entry leaked")
		}
	}
	var raw []byte
	if e := db.QueryRow("SELECT payload FROM lifeos_item WHERE id=$1", log["id"]).Scan(&raw); e != nil || bytes.Contains(raw, []byte(entry.Text)) {
		t.Fatal("private entry storage")
	}
	do("one", "mind-journal/save", fields{"entry": entry, "id": log["id"], "version": 0}, 409)
	if _, err := db.Exec("INSERT INTO sessions(digest,member,expires) VALUES($1,'one',now()+interval '1 hour')", digest("extra")); err != nil {
		t.Fatal(err)
	}
	create := fields{"command": "start", "plan": defaultFocus().Plan}
	one := do("one", "mind/timer", create, 200)
	two := do("extra", "mind/timer", create, 200)
	if two["stale"] != true || one["version"] != two["version"] {
		t.Fatal("stale timer overwrote current timer")
	}
	for _, app := range []string{"mind-journal", "mind"} {
		if _, err := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('one',$1,'fixture')", app); err != nil {
			t.Fatal(err)
		}
		do("one", "mind-journal/list", empty, 423)
		if _, err := db.Exec("INSERT INTO lifeos_app_grant(session_key,member,app,expires) VALUES($1,'one',$2,now()+interval '10 minutes')", digest("one"), app); err != nil {
			t.Fatal(err)
		}
	}
	do("extra", "mind-journal/access", empty, 423)
	if len(do("one", "mind-journal/list", empty, 200)["items"].([]any)) != 1 {
		t.Fatal("journal unavailable")
	}
	do("one", "mind/lock", empty, 200)
	do("one", "mind-journal/list", empty, 423)
	var n int
	if err := db.QueryRow("SELECT count(*) FROM lifeos_app_grant WHERE member='one'").Scan(&n); err != nil || n != 0 {
		t.Fatal("grant remained")
	}
	entry.Kind = "Mood"
	if entry.validate("mind") == nil {
		t.Fatal("journal entry accepted under mood")
	}
	if (focusPlan{20, 10, 8, 1, 40, 20, strings.Repeat("x", 300)}).valid() {
		t.Fatal("unbounded session")
	}
}

func TestJournalPromptsAndReflections(t *testing.T) {
	for _, kind := range []string{"Morning intention", "Evening reflection", "Achievement", "Prompt"} {
		entry := mindRecord{Kind: kind, At: time.Now().UnixMilli(), Text: "  Note  "}
		if kind != "Prompt" {
			entry.Prompt = "  Question?  "
		}
		if err := entry.validate("mind"); err == nil {
			t.Fatal("leaked to Mind", kind)
		}
		if err := entry.validate(mindJournal); err != nil {
			t.Fatal(kind, err)
		}
		if entry.Text != "Note" || (kind != "Prompt" && entry.Prompt != "Question?") {
			t.Fatal("incorrect snapshot", entry)
		}
	}
	prompt := mindRecord{Kind: "Prompt", At: time.Now().UnixMilli(), Text: "Question?", VoiceSeconds: 1}
	if prompt.validate(mindJournal) == nil {
		t.Fatal("allowed a voice prompt")
	}
	prompt.VoiceSeconds = 0
	prompt.Text = string(make([]byte, 2001))
	if prompt.validate(mindJournal) == nil {
		t.Fatal("oversized prompt")
	}
}

package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHobbyKochCheckpoint(t *testing.T) {
	var course []hobbyAttempt
	for i := 0; i < 11; i++ {
		p := hobbyAttempt{ID: randomID(), Topic: "Morse", Drill: "Koch quiz", Level: 1, Signal: "M", Total: 1}
		if i >= 2 {
			p.Correct = 1
		}
		course = updateKoch(course, p)
	}
	latest := course[0].ID
	stale := hobbyAttempt{ID: "late", Level: 1, Signal: "K"}
	course = updateKoch(course, stale)
	if len(course) != 10 || course[0].ID != latest {
		t.Fatal("late miss undid a pass")
	}
	course = updateKoch(course, hobbyAttempt{ID: "next", Level: 2, Signal: "U"})
	course = updateKoch(course, stale)
	if len(course) != 1 || course[0].ID != "next" {
		t.Fatal("incorrect level after sync")
	}
}

func TestHobbyReconnect(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	do := func(user, path string, body any, status int) fields {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/api/v1/hobbies/"+path, bytes.NewReader(raw))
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
	do("one", "arena", fields{"action": "duel"}, 200)
	live := do("two", "arena", fields{"action": "duel"}, 200)
	turn := do("two", "arena", fields{"action": "answer", "id": live["id"], "move": live["signal"]}, 200)
	if turn["score"] != float64(1) {
		t.Fatal(turn)
	}
	do("two", "arena", fields{"action": "leave"}, 200)
	do("one", "arena", fields{"action": "share"}, 200)
	do("one", "arena", fields{"action": "hide"}, 200)
	if _, err := db.Exec("INSERT INTO sessions(digest,member,expires) VALUES ($1,'one',now()+interval '1 hour')", digest("device-two")); err != nil {
		t.Fatal(err)
	}
	attempt := hobbyAttempt{ID: "reaction-one", Topic: "Lab", Drill: "Reaction", Input: "touch", Timed: true, Millis: 297, Level: 1, Correct: 1, Total: 1, Comparison: "untrusted", SameSession: true}
	record := fields{"action": "record", "attempt": attempt}
	do("one", "practice", record, 200)
	do("one", "practice", record, 200)
	for _, member := range []string{"one", "device-two"} {
		history := do(member, "practice", fields{}, 200)["attempts"].([]any)
		item := history[0].(fields)
		if len(history) != 1 || item["comparison"] != nil || item["input"] != "touch" || item["timed"] != true || (item["sameSession"] == true) != (member == "one") {
			t.Fatal("incorrect reaction cohort")
		}
	}
	quiz := hobbyAttempt{ID: "koch-final", Topic: "Morse", Drill: "Koch quiz", Signal: "X", Level: 40, Total: 1, Correct: 1}
	do("one", "practice", fields{"action": "record", "attempt": quiz}, 200)
	do("one", "practice", fields{"action": "record", "attempt": quiz}, 200)
	snapshot := do("device-two", "practice", fields{}, 200)
	quizzes := snapshot["attempts"].([]any)
	if len(snapshot["course"].([]any)) != 1 {
		t.Fatal("duplicated saved grade")
	}
	if len(quizzes) != 2 || quizzes[0].(fields)["signal"] != "X" || quizzes[0].(fields)["level"] != float64(40) {
		t.Fatal("lost quiz signal or replayed grade")
	}
	quiz.Level = 41
	do("one", "practice", fields{"action": "record", "attempt": quiz}, 400)
	quiz.Level = 12
	quiz.Signal = "XX"
	do("one", "practice", fields{"action": "record", "attempt": quiz}, 400)
	quiz.Signal = "X"
	do("one", "practice", fields{"action": "record", "attempt": quiz}, 400)
	quiz.Topic, quiz.Drill = "Lab", "Sequence"
	do("one", "practice", fields{"action": "record", "attempt": quiz}, 400)
	quiz.Signal = ""
	quiz.Level = 31
	do("one", "practice", fields{"action": "record", "attempt": quiz}, 400)
	attempt.Input = "phone-id"
	do("one", "practice", fields{"action": "record", "attempt": attempt}, 400)
	// Simulate the practice log rolling past the last quiz in this test schema.
	if _, err := db.Exec("DELETE FROM lifeos_item WHERE app='hobbies' AND kind='practice' AND owner='one'"); err != nil {
		t.Fatal(err)
	}
	restored := do("device-two", "practice", fields{}, 200)
	saved := restored["course"].([]any)
	if len(restored["attempts"].([]any)) != 0 || len(saved) != 1 || saved[0].(fields)["level"] != float64(40) || saved[0].(fields)["signal"] != "X" {
		t.Fatal("lost course when history expired")
	}
	other := do("two", "practice", fields{}, 200)
	if len(other["course"].([]any)) != 0 || len(other["attempts"].([]any)) != 0 {
		t.Fatal("practice leak")
	}
}

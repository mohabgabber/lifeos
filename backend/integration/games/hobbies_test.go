package games

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	"lifeos/backend/games"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHobbyReconnect(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	do := func(user, path string, body any, status int) platform.Fields {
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
		var data platform.Fields
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	do("one", "arena", platform.Fields{"action": "duel"}, 200)
	live := do("two", "arena", platform.Fields{"action": "duel"}, 200)
	turn := do("two", "arena", platform.Fields{"action": "answer", "id": live["id"], "move": live["signal"]}, 200)
	if turn["score"] != float64(1) {
		t.Fatal(turn)
	}
	do("two", "arena", platform.Fields{"action": "leave"}, 200)
	do("one", "arena", platform.Fields{"action": "share"}, 200)
	do("one", "arena", platform.Fields{"action": "hide"}, 200)
	if _, err := db.Exec("INSERT INTO sessions(digest,member,expires) VALUES ($1,'one',now()+interval '1 hour')", platform.Digest("device-two")); err != nil {
		t.Fatal(err)
	}
	attempt := games.HobbyAttempt{ID: "reaction-one", Topic: "Lab", Drill: "Reaction", Input: "touch", Timed: true, Millis: 297, Level: 1, Correct: 1, Total: 1, Comparison: "untrusted", SameSession: true}
	record := platform.Fields{"action": "record", "attempt": attempt}
	do("one", "practice", record, 200)
	do("one", "practice", record, 200)
	for _, member := range []string{"one", "device-two"} {
		history := do(member, "practice", platform.Fields{}, 200)["attempts"].([]any)
		item := history[0].(platform.Fields)
		if len(history) != 1 || item["comparison"] != nil || item["input"] != "touch" || item["timed"] != true || (item["sameSession"] == true) != (member == "one") {
			t.Fatal("incorrect reaction cohort")
		}
	}
	quiz := games.HobbyAttempt{ID: "koch-final", Topic: "Morse", Drill: "Koch quiz", Signal: "X", Level: 40, Total: 1, Correct: 1}
	do("one", "practice", platform.Fields{"action": "record", "attempt": quiz}, 200)
	do("one", "practice", platform.Fields{"action": "record", "attempt": quiz}, 200)
	snapshot := do("device-two", "practice", platform.Fields{}, 200)
	quizzes := snapshot["attempts"].([]any)
	if len(snapshot["course"].([]any)) != 1 {
		t.Fatal("duplicated saved grade")
	}
	if len(quizzes) != 2 || quizzes[0].(platform.Fields)["signal"] != "X" || quizzes[0].(platform.Fields)["level"] != float64(40) {
		t.Fatal("lost quiz signal or replayed grade")
	}
	quiz.Level = 41
	do("one", "practice", platform.Fields{"action": "record", "attempt": quiz}, 400)
	quiz.Level = 12
	quiz.Signal = "XX"
	do("one", "practice", platform.Fields{"action": "record", "attempt": quiz}, 400)
	quiz.Signal = "X"
	do("one", "practice", platform.Fields{"action": "record", "attempt": quiz}, 400)
	quiz.Topic, quiz.Drill = "Lab", "Sequence"
	do("one", "practice", platform.Fields{"action": "record", "attempt": quiz}, 400)
	quiz.Signal = ""
	quiz.Level = 31
	do("one", "practice", platform.Fields{"action": "record", "attempt": quiz}, 400)
	attempt.Input = "phone-id"
	do("one", "practice", platform.Fields{"action": "record", "attempt": attempt}, 400)
	// Simulate the practice log rolling past the last quiz in this test schema.
	if _, err := db.Exec("DELETE FROM lifeos_item WHERE app='hobbies' AND kind='practice' AND owner='one'"); err != nil {
		t.Fatal(err)
	}
	restored := do("device-two", "practice", platform.Fields{}, 200)
	saved := restored["course"].([]any)
	if len(restored["attempts"].([]any)) != 0 || len(saved) != 1 || saved[0].(platform.Fields)["level"] != float64(40) || saved[0].(platform.Fields)["signal"] != "X" {
		t.Fatal("lost course when history expired")
	}
	other := do("two", "practice", platform.Fields{}, 200)
	if len(other["course"].([]any)) != 0 || len(other["attempts"].([]any)) != 0 {
		t.Fatal("practice leak")
	}
}

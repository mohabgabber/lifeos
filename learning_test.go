package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"
)

func sampleCourse(t *testing.T) learnCourse {
	raw, e := os.ReadFile("contracts/course/example.lifeos-course")
	if e != nil {
		t.Fatal(e)
	}
	bundle, e := learnUnpack(raw)
	if e != nil {
		t.Fatal(e)
	}
	if len(bundle.Course.Questions) != 7 {
		t.Fatal("missing questions")
	}
	for _, badData := range [][]byte{bytes.ReplaceAll(raw, []byte("course.json"), []byte("../file.txt")), bytes.Replace(raw, []byte("garden"), []byte("garage"), 1), raw[:len(raw)/2]} {
		if _, e = learnUnpack(badData); e == nil {
			t.Fatal("accepted invalid archive")
		}
	}
	return bundle.Course
}
func TestCoursePackageAndScores(t *testing.T) {
	c := sampleCourse(t)
	for _, q := range c.Questions {
		if q.Kind != "free" && q.grade(q.Answers) != 1 {
			t.Fatal(q.Kind)
		}
	}
	if c.Questions[1].grade([]string{"square metres", "square metres"}) != .5 || c.Questions[3].grade([]string{"metres", "metres"}) != .5 {
		t.Fatal("partial credit")
	}
	c.Lessons[0].Requires = []string{c.Lessons[1].ID}
	if c.validate(nil) == nil {
		t.Fatal("prerequisite cycle")
	}
}
func TestLearningReplay(t *testing.T) {
	history := []reviewEvent{{Algorithm: learnAlgorithm, ID: "a", Card: "x", Day: "2024-02-28", Grade: "Good"}, {Algorithm: learnAlgorithm, ID: "b", Card: "x", Day: "2024-02-29", Grade: "Hard"}, {Algorithm: learnAlgorithm, ID: "c", Undo: "b"}}
	a, _ := replayReviews(history)
	b, _ := replayReviews(history)
	if !reflect.DeepEqual(a, b) || a.Cards["x"].Due != "2024-02-29" || a.Last != "a" || a.Days["2024-02-29"] != 0 {
		t.Fatal("replay", a)
	}
	for i := range 8 {
		history = append(history, reviewEvent{ID: string(rune('m' + i)), Day: "2024-02-29", Card: "z", Grade: "Again", Algorithm: learnAlgorithm})
	}
	d, _ := replayReviews(history)
	if !d.Cards["z"].Suspended {
		t.Fatal("leech")
	}
}
func TestLearningPrivateCourse(t *testing.T) {

	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	do := func(user, path string, body any, status int) fields {
		t.Helper()
		raw, _ := json.Marshal(body)
		route := "/api/v1/learning/" + path
		if path == "inbox" {
			route = "/api/v1/inbox"
		}
		r := httptest.NewRequest("POST", route, bytes.NewReader(raw))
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

	c := sampleCourse(t)
	id := do("one", "save", fields{"course": c}, 200)["id"]
	do("two", "open", fields{"id": id}, 404)
	do("one", "save", fields{"course": c}, 409)
	open := do("one", "open", fields{"id": id}, 200)
	if len(open["assets"].([]any)) != 0 {
		t.Fatal("text-only course has attachments")
	}
	do("one", "stream", fields{"id": id, "slot": "original", "version": 99, "offline": true}, 409)
	do("two", "stream", fields{"id": id, "slot": "original", "version": 99, "offline": true}, 404)
	if key, ok := open["reviewKey"].(string); !ok || len(key) < 32 {
		t.Fatal("missing private queue key")
	}
	for _, q := range open["course"].(fields)["questions"].([]any) {
		if q.(fields)["answers"] != nil || q.(fields)["explanation"] != nil {
			t.Fatal("key visible before grading")
		}
	}
	do("one", "progress", fields{"action": "complete", "lesson": "tiles", "id": id}, 400)
	do("one", "progress", fields{"action": "complete", "lesson": "edges", "id": id}, 200)
	do("one", "progress", fields{"action": "complete", "lesson": "tiles", "id": id}, 409)
	do("one", "progress", fields{"action": "complete", "lesson": "tiles", "version": 1, "id": id}, 200)
	for _, member := range []string{"one", "two"} {
		summary := do(member, "academy", fields{"action": "journey"}, 200)
		if (member == "one" && summary["xp"] != float64(40)) || (member == "two" && summary["xp"] != float64(0)) {
			t.Fatal("unexpected private XP", member, summary)
		}
	}
	for range 2 {
		d := do("one", "review", fields{"id": id, "card": "perimeter", "grade": "Easy", "event": "a", "day": time.Now().Format(time.DateOnly)}, 200)
		if d["version"] != float64(1) {
			t.Fatal("duplicate event")
		}
	}
	when := time.Now().Add(-time.Hour)
	offline := fields{"id": id, "card": "perimeter", "grade": "Again", "event": "offline-B", "version": 1, "courseRevision": c.Revision, "day": when.Format(time.DateOnly), "at": when.UnixMilli()}
	offline["courseRevision"] = c.Revision + 1
	do("one", "review", offline, 409)
	offline["courseRevision"] = c.Revision
	for range 2 {
		if do("one", "review", offline, 200)["version"] != float64(2) {
			t.Fatal("offline retry")
		}
	}
	offline["event"] = "stale-1"
	do("one", "review", offline, 409)
	events := do("one", "events", fields{"id": id}, 200)["events"].([]any)
	if len(events) != 2 || events[1].(fields)["at"] != float64(when.UnixMilli()) {
		t.Fatal("lost review timestamp")
	}
	first := do("one", "exam", fields{"id": id, "action": "start", "seed": 42, "minutes": 5}, 200)
	do("one", "exam", fields{"id": id, "action": "answer", "version": first["version"], "answers": fields{"walk": []string{"22 m"}}}, 200)
	same := do("one", "open", fields{"id": id}, 200)["exam"].(fields)
	if !reflect.DeepEqual(same["data"].(fields)["order"], first["data"].(fields)["order"]) || same["data"].(fields)["results"] != nil {
		t.Fatal("bad resume")
	}
	report := func(who string, version any, rev int, status int) fields {
		return do(who, "exam", fields{"id": id, "action": "performance", "version": version, "courseRevision": rev}, status)
	}
	report("one", same["version"], c.Revision, 400)
	report("two", same["version"], c.Revision, 404)
	result := do("one", "exam", fields{"id": id, "action": "submit", "version": same["version"]}, 200)
	if result["data"].(fields)["results"].(fields)["walk"].(fields)["score"] != float64(1) {
		t.Fatal("grading")
	}
	before := report("one", result["version"], c.Revision, 200)
	if before["graded"] != float64(6) || before["missed"] != float64(5) || before["sessions"].([]any)[0].(fields)["pending"] != float64(1) {
		t.Fatal("self grading should be pending", before)
	}
	marked := do("one", "exam", fields{"id": id, "action": "mark", "version": result["version"], "key": "why", "limit": 50}, 200)
	report("one", result["version"], c.Revision, 409)
	report("one", marked["version"], c.Revision+1, 409)
	retry := func(v any) fields {
		return do("one", "exam", fields{"id": id, "action": "practiceMisses", "version": v, "courseRevision": c.Revision}, 200)
	}
	second := retry(marked["version"])
	if len(second["data"].(fields)["order"].([]any)) != 6 || second["data"].(fields)["results"] != nil {
		t.Fatal("bad practice set")
	}
	again := do("one", "exam", fields{"id": id, "action": "submit", "version": second["version"], "answers": fields{"name": []string{"perimeter"}}}, 200)
	trend := report("one", again["version"], c.Revision, 200)
	if len(trend["sessions"].([]any)) != 2 || trend["graded"] != float64(12) || trend["points"] != 2.5 || trend["unique"] != float64(7) || trend["missed"] != float64(5) || len(trend["topics"].([]any)) < 2 {
		t.Fatal("incorrect cross-attempt report", trend)
	}
	rawReport, _ := json.Marshal(trend)
	for _, s := range []string{"perimeter", "22 m", "explanation", "walk", "answers"} {
		if bytes.Contains(rawReport, []byte(s)) {
			t.Fatal("report exposed answers")
		}
	}
	third := retry(again["version"])
	for _, q := range third["data"].(fields)["order"].([]any) {
		if q == "walk" || q == "name" {
			t.Fatal("correct answer kept as miss")
		}
	}
	c.Questions = nil
	c.Title = "New revision"
	do("one", "save", fields{"id": id, "version": 1, "course": c}, 200)
	if len(report("one", third["version"], c.Revision+1, 200)["sessions"].([]any)) != 0 {
		t.Fatal("mixed revisions")
	}
	if len(do("one", "history", fields{"id": id}, 200)["history"].([]any)) != 2 {
		t.Fatal("no history")
	}
	do("one", "archive", fields{"id": id, "version": 2}, 200)
	do("one", "open", fields{"id": id}, 404)

	t.Run("study reminders", func(t *testing.T) {
		student := "two"
		syllabus := learnCourse{Title: "Private techniques", Package: "private-study", Lessons: []learnLesson{
			{ID: "left", Title: "Left hand", Text: "First sequence"}, {ID: "right", Title: "Right hand", Text: "Second sequence"},
		}}
		courseID := do(student, "save", fields{"course": syllabus}, 200)["id"]
		version := 0
		change := func(action, lesson string, at int64) {
			t.Helper()
			result := do(student, "progress", fields{"action": action, "lesson": lesson, "version": version, "id": courseID, "at": at}, 200)
			version = int(result["version"].(float64))
		}
		next := func() int64 {
			t.Helper()
			data := do(student, "catalog", fields{}, 200)["items"].([]any)[0].(fields)["data"].(fields)
			if data["reminder"] == nil {
				return 0
			}
			return int64(data["reminder"].(float64))
		}
		base := time.Now().UTC().Truncate(5 * time.Minute).Add(time.Hour)
		when := base.UnixMilli()
		after := base.Add(time.Minute).UnixMilli()
		change("schedule", "left", when)
		change("schedule", "right", when)
		change("schedule", "left", after)
		if next() != when {
			t.Fatal("rescheduling displaced a simultaneous lesson")
		}
		change("schedule", "right", 0)
		if next() != after {
			t.Fatal("did not cancel reminder")
		}
		change("schedule", "right", when)
		poll := func(at time.Time, count int) {
			t.Helper()
			if err := s.studyDue(t.Context(), at); err != nil {
				t.Fatal(err)
			}
			wall := do(student, "inbox", fields{}, 200)["items"].([]any)
			if len(wall) != count {
				t.Fatalf("want %d study reminders, got %v", count, wall)
			}
			for _, v := range wall {
				m := v.(fields)
				if len(m) != 5 || m["app"] != "learning" || m["event"] != "study-reminder" || m["seen"] != false {
					t.Fatal("private data in alert", m)
				}
			}
		}
		poll(base.Add(-time.Second), 0)
		if _, err := db.Exec("INSERT INTO lifeos_app_policy(app,member,enabled) VALUES('learning','two',false) ON CONFLICT(app,member) DO UPDATE SET enabled=false"); err != nil {
			t.Fatal(err)
		}
		poll(base, 0)
		var n int
		if err := db.QueryRow("SELECT count(*) FROM lifeos_notice WHERE app='learning'").Scan(&n); err != nil || n != 0 {
			t.Fatal("disabled course created notification", err)
		}
		if _, err := db.Exec("UPDATE lifeos_app_policy SET enabled=true WHERE app='learning' AND member='two'"); err != nil {
			t.Fatal(err)
		}
		poll(base, 1)
		do(student, "open", fields{"id": courseID}, 200)
		poll(base.Add(time.Minute), 1)
		poll(base.Add(2*time.Minute), 1)
		if len(do("one", "inbox", fields{}, 200)["items"].([]any)) != 0 {
			t.Fatal("study reminder crossed accounts")
		}
		change("complete", "right", 0)
		if next() != after {
			t.Fatal("completion did not clear reminder")
		}
		change("schedule", "left", base.Add(30*time.Minute).UnixMilli())
		syllabus.Lessons = syllabus.Lessons[1:]
		do(student, "save", fields{"id": courseID, "version": 1, "course": syllabus}, 200)
		if next() != 0 {
			t.Fatal("stale reminder for deleted lesson")
		}
		version++
		change("reset", "right", 0)
		change("schedule", "right", base.Add(time.Hour).UnixMilli())
		do(student, "archive", fields{"id": courseID, "version": 2}, 200)
		poll(base.Add(2*time.Hour), 1)
		if err := db.QueryRow("SELECT count(*) FROM lifeos_study_due").Scan(&n); err != nil || n != 0 {
			t.Fatal("stale study times after archive", err)
		}
	})

}

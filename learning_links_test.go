package main

import (
	"testing"
	"time"
)

func TestStudyLocatorBoundary(t *testing.T) {
	for _, loc := range []studyLocator{{App: "research", ID: "x", Document: "paper", Anchor: "intro"}} {
		if !loc.valid() {
			t.Fatalf("valid locator rejected %+v", loc)
		}
	}
	for _, loc := range []studyLocator{{App: "books", ID: "x", Offset: 2}, {App: "newsroom", ID: "x", Document: "file"}, {App: "research", ID: "x"}, {App: "finance", ID: "x"}, {App: "books", ID: "../x"}} {
		if loc.valid() {
			t.Fatalf("invalid locator accepted %+v", loc)
		}
	}
}

func TestStudyLinksArePrivateAndVersioned(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	call := settingsClient(t, &server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)})
	const path = "v1/learning/study-links"
	course := call("one", "v1/learning/save", fields{"course": sampleCourse(t)}, 200)["id"]
	card := fields{"question": "Explain perimeter", "answer": "Length around a shape", "source": fields{"app": "research", "id": "private-source", "document": "paper"}, "course": course}
	create := fields{"command": "create", "key": randomID(), "card": card}
	call("two", path, create, 400)
	first := call("one", path, create, 200)
	if first["audience"] != "private" || first["version"] != float64(1) {
		t.Fatal("unexpected card state")
	}
	id := first["id"]
	if len(call("two", path, fields{"command": "list"}, 200)["items"].([]any)) != 0 {
		t.Fatal("private cards leaked across accounts")
	}
	grade := fields{"id": id, "version": 1, "command": "known"}
	call("two", path, grade, 404)
	reviewed := call("one", path, grade, 200)
	if reviewed["data"].(fields)["due"].(float64) < float64(time.Now().Add(23*time.Hour).UnixMilli()) {
		t.Fatal("review not scheduled")
	}
	call("one", path, grade, 409)
	grade["version"] = 2
	call("one", path, grade, 400)
	retry := call("one", path, create, 200)
	if retry["id"] != id || retry["version"] != float64(2) {
		t.Fatal("duplicate create reset review")
	}
	call("one", path, fields{"id": id, "version": 2, "command": "delete"}, 200)
	if len(call("one", path, fields{"command": "list"}, 200)["items"].([]any)) != 0 {
		t.Fatal("deleted card is still visible")
	}
}

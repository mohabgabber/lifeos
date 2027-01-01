package academy

import (
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"testing"
	"time"
)

func TestStudyLinksArePrivateAndVersioned(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	call := integrationfixtures.SettingsClient(t, &platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)})
	const path = "v1/learning/study-links"
	course := call("one", "v1/learning/save", platform.Fields{"course": integrationfixtures.SampleCourse(t)}, 200)["id"]
	card := platform.Fields{"question": "Explain perimeter", "answer": "Length around a shape", "source": platform.Fields{"app": "research", "id": "private-source", "document": "paper"}, "course": course}
	create := platform.Fields{"command": "create", "key": platform.RandomID(), "card": card}
	call("two", path, create, 400)
	first := call("one", path, create, 200)
	if first["audience"] != "private" || first["version"] != float64(1) {
		t.Fatal("unexpected card state")
	}
	id := first["id"]
	if len(call("two", path, platform.Fields{"command": "list"}, 200)["items"].([]any)) != 0 {
		t.Fatal("private cards leaked across accounts")
	}
	grade := platform.Fields{"id": id, "version": 1, "command": "known"}
	call("two", path, grade, 404)
	reviewed := call("one", path, grade, 200)
	if reviewed["data"].(platform.Fields)["due"].(float64) < float64(time.Now().Add(23*time.Hour).UnixMilli()) {
		t.Fatal("review not scheduled")
	}
	call("one", path, grade, 409)
	grade["version"] = 2
	call("one", path, grade, 400)
	retry := call("one", path, create, 200)
	if retry["id"] != id || retry["version"] != float64(2) {
		t.Fatal("duplicate create reset review")
	}
	call("one", path, platform.Fields{"id": id, "version": 2, "command": "delete"}, 200)
	if len(call("one", path, platform.Fields{"command": "list"}, 200)["items"].([]any)) != 0 {
		t.Fatal("deleted card is still visible")
	}
}

package journal

import (
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"testing"
)

func TestDiaryFormattedRoundTrip(t *testing.T) {
	_, call := integrationfixtures.DiaryFixture(t)
	appearance := platform.Fields{"theme": "Forest", "size": 18, "width": 700, "height": 1.5, "font": "Serif"}
	call("two", "diary/appearance", platform.Fields{"appearance": appearance}, 200)
	note := platform.Fields{"title": "My day", "text": "A story", "day": "2025-05-01", "at": 1746092400000, "draft": "stableDraft", "document": platform.Fields{"schema": 1, "blocks": []any{platform.Fields{"id": "b1", "type": "quote", "text": "A story"}}}}
	saved := call("two", "diary/save", note, 200)
	if again := call("two", "diary/save", note, 200); again["id"] != saved["id"] || again["version"] != saved["version"] {
		t.Fatal("response lost on create")
	}
	note["title"] = "Another title"
	call("two", "diary/save", note, 409)
	note["id"] = saved["id"]
	note["version"] = 1
	updated := call("two", "diary/save", note, 200)
	if again := call("two", "diary/save", note, 200); again["version"] != updated["version"] {
		t.Fatal("response lost on edit")
	}
	note["title"] = "Stale edit"
	call("two", "diary/save", note, 409)
	page := call("two", "diary/list", platform.Fields{}, 200)
	if page["appearance"].(map[string]any)["theme"] != "Forest" || len(page["items"].([]any)) != 1 {
		t.Fatal("journal state")
	}
	other := call("one", "diary/list", platform.Fields{}, 200)
	if other["appearance"] != nil || len(other["items"].([]any)) != 0 {
		t.Fatal("private journal crossed accounts")
	}
	call("two", "diary/save", platform.Fields{"text": "lost formatting", "id": saved["id"], "version": 2}, 409)
}

package daily

import (
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"testing"
	"time"
)

func TestHomeBriefPersonal(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	call := integrationfixtures.SettingsClient(t, &s)
	load := func(user, op string) map[string]any {
		return call(user, "v1/handoff", platform.Fields{"op": "brief", "state": platform.Fields{"op": op, "key": "projects"}}, 200)
	}
	first := load("one", "")
	if first["owner"] != "one" || first["audio"] == "" || first["items"] == nil {
		t.Fatal("missing day briefing")
	}
	load("one", "topic")
	if load("one", "")["hidden"].(map[string]any)["projects"] != true {
		t.Fatal("topic preference did not persist")
	}
	if load("two", "")["hidden"].(map[string]any)["projects"] == true {
		t.Fatal("preferences leaked to another member")
	}
}

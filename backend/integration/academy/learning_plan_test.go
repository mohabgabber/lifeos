package academy

import (
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"testing"
	"time"
)

func TestStudyPlanSchedulePrivateVersionedAndReadOnly(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	call := integrationfixtures.SettingsClient(t, &platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)})
	course := call("one", "v1/learning/save", platform.Fields{"course": integrationfixtures.SampleCourse(t)}, 200)["id"]
	path := "v1/learning/academy"
	date := time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)
	save := platform.Fields{"action": "examGoal", "version": 0, "id": course, "goal": platform.Fields{"daily": 15, "examDay": date}}
	call("one", path, save, 200)
	call("one", path, save, 409)
	for range 2 {
		rows := call("one", path, platform.Fields{"action": "studyPlan"}, 200)["courses"].([]any)
		if len(rows) != 1 {
			t.Fatalf("course missing in study plan %v", rows)
		}
		row := rows[0].(platform.Fields)
		if row["version"] != float64(1) || row["daily"] != float64(15) || row["examDay"] != date {
			t.Fatalf("schedule changed %v", row)
		}
	}
	if rows := call("two", path, platform.Fields{"action": "studyPlan"}, 200)["courses"].([]any); len(rows) != 0 {
		t.Fatal("study plan leaked")
	}
}

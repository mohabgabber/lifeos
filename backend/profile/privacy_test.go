package profile

import (
	"archive/zip"
	"fmt"
	"io"
	dailymodel "lifeos/backend/daily/model"
	profilemodel "lifeos/backend/profile/model"
	profileservice "lifeos/backend/profile/service"
	"testing"
)

func TestPrivacyCategoriesAndSize(t *testing.T) {
	for _, id := range []string{"", "finance", "cinema", "private", "security", "../diary", "Diary"} {
		if app, _ := profilemodel.PrivacyScope(id); app != "" {
			t.Fatal("unexpected scope", id)
		}
	}
	for _, id := range []string{"diary", "writing", "routes", "browser", "planning", "time", "wellbeing", "reflections", "health", "goals", "photos", "mind", "profile", "coaching"} {
		app, kinds := profilemodel.PrivacyScope(id)
		if app == "" || len(kinds) == 0 {
			t.Fatal("missing scope", id)
		}
		for _, kind := range kinds {
			if app == "daily" && dailymodel.DailyScope(kind) != dailymodel.DailyScope(kinds[0]) {
				t.Fatal("mixed permissions", id)
			}
		}
	}
	// Exercise the former 48 MiB boundary without retaining the archive in RAM.
	z := profileservice.PrivacyArchive{Zip: zip.NewWriter(io.Discard)}
	chunk := make([]byte, 1<<20)
	for n := 0; n < 50; n++ {
		if err := z.Add(fmt.Sprintf("%d.jpg", n), chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Zip.Close(); err != nil {
		t.Fatal(err)
	}

}

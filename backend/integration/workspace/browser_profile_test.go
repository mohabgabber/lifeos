package workspace

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	dailymodel "lifeos/backend/daily/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCompanionPreferencesMerge(t *testing.T) {
	saved := map[string]profilemodel.BrowserChoice{"titles": {Value: "on", At: 2}, "category:github.com": {Value: "Auto", At: 8}}
	changed, e := profilemodel.MergeBrowserChoices(saved, map[string]profilemodel.BrowserChoice{
		"titles": {Value: "off", At: 1}, "category:github.com": {Value: "Learning", At: 5}, "productivity:youtube.com": {Value: "Distracting", At: 4},
	}, 10)
	if e != nil || !changed || saved["titles"].Value != "on" || saved["category:github.com"].Value != "Auto" || saved["productivity:youtube.com"].Value != "Distracting" {
		t.Fatal(saved, e)
	}
	for _, k := range []string{"category:a.local", "category:example.net/private", "category:example.net?token=x", "name", "page", "category:"} {
		if profilemodel.ValidBrowserChoice(k, profilemodel.BrowserChoice{Value: "Other", At: 2}, 10) {
			t.Fatal(k)
		}
	}
}

func TestCompanionProfileAccess(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := &platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(s)
	call := integrationfixtures.SettingsRoutesClient(t, api)
	device := "2dbf943e-83ac-40fb-a542-ffbe5cfaaa03"
	enroll := func(id string) platform.Fields {
		return call(id, "v1/daily/browser-connect", platform.Fields{"member": id, "device": device}, 200)
	}
	query := func(token platform.Fields, member string, profile any, changes platform.Fields, status int) platform.Fields {
		t.Helper()
		b, _ := json.Marshal(platform.Fields{"profile": platform.Fields{"member": member, "ticket": profile, "changes": changes}})
		r := httptest.NewRequest("POST", "/api/v1/daily/device-import", bytes.NewReader(b))
		r.Header.Set("Authorization", "Device "+token["ticket"].(string))
		r.Header.Set("Origin", dailymodel.DailyExtensionOrigin)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("HTTP %d expected %d", w.Code, status)
		}
		var out platform.Fields
		if status == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	one := enroll("one")
	query(one, "one", one["ticket"], nil, 403)
	query(one, "two", one["profileTicket"], nil, 403)
	first := query(one, "one", one["profileTicket"], platform.Fields{"titles": profilemodel.BrowserChoice{Value: "on", At: 12}}, 200)
	if first["accountName"] == "" || first["accountName"] != one["accountName"] || len(first["choices"].(map[string]any)) != 1 {
		t.Fatal("missing account data")
	}
	other := enroll("two")
	query(other, "two", one["profileTicket"], nil, 403)
	if len(query(other, "two", other["profileTicket"], nil, 200)["choices"].(map[string]any)) != 0 {
		t.Fatal("other account received site preferences")
	}
	again := enroll("one")
	if len(query(again, "one", again["profileTicket"], nil, 200)["choices"].(map[string]any)) != 1 {
		t.Fatal("lost preferences on reconnect")
	}
}

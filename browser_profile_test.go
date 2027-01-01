package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCompanionPreferencesMerge(t *testing.T) {
	saved := map[string]browserChoice{"titles": {"on", 2}, "category:github.com": {"Auto", 8}}
	changed, e := mergeBrowserChoices(saved, map[string]browserChoice{
		"titles": {"off", 1}, "category:github.com": {"Learning", 5}, "productivity:youtube.com": {"Distracting", 4},
	}, 10)
	if e != nil || !changed || saved["titles"].Value != "on" || saved["category:github.com"].Value != "Auto" || saved["productivity:youtube.com"].Value != "Distracting" {
		t.Fatal(saved, e)
	}
	for _, k := range []string{"category:a.local", "category:example.net/private", "category:example.net?token=x", "name", "page", "category:"} {
		if validBrowserChoice(k, browserChoice{"Other", 2}, 10) {
			t.Fatal(k)
		}
	}
}

func TestCompanionProfileAccess(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := &server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	call := settingsRoutesClient(t, api)
	device := "2dbf943e-83ac-40fb-a542-ffbe5cfaaa03"
	enroll := func(id string) fields {
		return call(id, "v1/daily/browser-connect", fields{"member": id, "device": device}, 200)
	}
	query := func(token fields, member string, profile any, changes fields, status int) fields {
		t.Helper()
		b, _ := json.Marshal(fields{"profile": fields{"member": member, "ticket": profile, "changes": changes}})
		r := httptest.NewRequest("POST", "/api/v1/daily/device-import", bytes.NewReader(b))
		r.Header.Set("Authorization", "Device "+token["ticket"].(string))
		r.Header.Set("Origin", dailyExtensionOrigin)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("HTTP %d expected %d", w.Code, status)
		}
		var out fields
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
	first := query(one, "one", one["profileTicket"], fields{"titles": browserChoice{"on", 12}}, 200)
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

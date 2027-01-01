package daily

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"lifeos/backend"
	dailymodel "lifeos/backend/daily/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPrivateVoiceJournal(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	call := func(user, path string, data platform.Fields, status int) platform.Fields {
		t.Helper()
		raw, _ := json.Marshal(data)
		req := httptest.NewRequest("POST", "/api/v1/"+path, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+user)
		req.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s expected %d got %d", path, status, w.Code)
		}
		var out platform.Fields
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	save := "mind-journal/save"
	voice := "mind-journal/voice"
	pcm := bytes.Repeat([]byte{19, 85}, (platform.AppChunk+dailymodel.VoiceBytesPerSecond)/2)
	note := dailymodel.MindRecord{Kind: "Worry", At: time.Now().UnixMilli(), VoiceSeconds: 90}
	call("two", save, platform.Fields{"entry": note}, 400)
	call("two", save, platform.Fields{"entry": note, "voice": []byte{1, 2}}, 400)
	call("two", "mind/save", platform.Fields{"entry": note, "voice": []byte{1, 2}}, 400)
	res := call("two", save, platform.Fields{"entry": note, "voice": pcm}, 200)
	id := res["id"]
	entry := platform.Fields{"id": id, "version": 1}
	if res["data"].(platform.Fields)["voiceSeconds"] != float64(34) {
		t.Fatal("trusted client duration")
	}
	if len(call("two", "mind-journal/list", platform.Fields{}, 200)["items"].([]any)) != 1 {
		t.Fatal("entry not listed")
	}
	call("one", voice, entry, 404)
	call("two", "mind/voice", entry, 404)
	if call("two", voice, entry, 200)["voice"] != base64.StdEncoding.EncodeToString(pcm) {
		t.Fatal("audio round trip")
	}
	for _, gate := range []string{"mind", "mind-journal"} {
		if _, err := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('two',$1,'fixture')", gate); err != nil {
			t.Fatal(err)
		}
		call("two", voice, entry, 423)
		if _, err := db.Exec("DELETE FROM lifeos_app_lock WHERE member='two' AND app=$1", gate); err != nil {
			t.Fatal(err)
		}
	}
	note.Text = "Edited reflection"
	call("two", save, platform.Fields{"entry": note, "version": 1, "id": id}, 200)
	call("two", voice, entry, 409)
	entry["version"] = 2
	call("two", voice, entry, 200)
	call("two", save, platform.Fields{"entry": note, "version": 2, "id": id, "removeVoice": true}, 200)
	entry["version"] = 3
	call("two", voice, entry, 404)
	var count int
	if err := db.QueryRow("SELECT count(*) FROM lifeos_file_part WHERE app='mind-journal'").Scan(&count); err != nil || count != 0 {
		t.Fatal(err, count)
	}
}

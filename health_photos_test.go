package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPrivateProgressPhotos(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	api := (&server{db: db, zone: time.UTC}).handler()
	send := func(user, path string, body []byte, status int) []byte {
		t.Helper()
		method := "POST"
		if body == nil {
			method = "GET"
		}
		req := httptest.NewRequest(method, "/api/v1/health/"+path, bytes.NewReader(body))
		req.Header.Set("X-Ledger", "1")
		req.Header.Set("X-Photo-Day", "2026-02-25")
		req.Header.Set("X-Photo-Angle", "side")
		req.Header.Set("Authorization", "Bearer "+user)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s got %d want %d", path, w.Code, status)
		}
		return w.Body.Bytes()
	}
	call := func(user, op string, data fields, status int) fields {
		t.Helper()
		raw, _ := json.Marshal(data)
		var out fields
		if err := json.Unmarshal(send(user, op, raw, status), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	photo, _ := base64.StdEncoding.DecodeString(profilePicture(t, 600, 900))
	send("two", "photo-add", []byte("invalid"), 400)
	for i := 0; i < 2; i++ {
		send("two", "photo-add", photo, 200)
	}
	rows := call("two", "photos", fields{}, 200)["photos"].([]any)
	if len(rows) != 1 || len(call("one", "photos", fields{}, 200)["photos"].([]any)) != 0 {
		t.Fatal("duplicate or owner access")
	}
	id := rows[0].(fields)["id"]
	var data []byte
	if err := db.QueryRow("SELECT payload FROM lifeos_item WHERE id=$1", id).Scan(&data); err != nil || bytes.Contains(data, []byte("2026-02-25")) {
		t.Fatal("photo metadata not private")
	}
	call("one", "photo-view", fields{"id": id}, 404)
	remove := fields{"id": id, "version": 1, "confirm": true}
	call("one", "photo-remove", remove, 404)
	var filePath string
	for _, preview := range []bool{true, false} {
		ticket := call("two", "photo-view", fields{"id": id, "preview": preview}, 200)
		filePath = ticket["path"].(string)[len("/api/v1/health/"):]
		send("one", filePath, nil, 404)
		raw := send("two", filePath, nil, 200)
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
		if err != nil || bytes.Contains(raw, []byte("extra metadata")) || preview && cfg.Height != 320 || !preview && cfg.Height != 900 {
			t.Fatal("bad rendition", err, cfg)
		}
	}
	if _, err := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('two','health','fixture')"); err != nil {
		t.Fatal(err)
	}
	call("two", "photos", fields{}, 423)
	send("two", filePath, nil, 404)
	if _, err := db.Exec("DELETE FROM lifeos_app_lock WHERE member='two'"); err != nil {
		t.Fatal(err)
	}
	call("two", "photo-remove", fields{"id": id, "version": 2, "confirm": true}, 409)
	call("two", "photo-remove", remove, 200)
	send("two", filePath, nil, 404)
	var remaining int
	if err := db.QueryRow("SELECT count(*) FROM lifeos_file_part WHERE app='health'").Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("deleted bytes remained")
	}
}

func TestProgressOrientation(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 800, 600))
	out, err := progressJPEG(src, 6, 320)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil || cfg.Width != 240 || cfg.Height != 320 {
		t.Fatal(cfg, err)
	}
}

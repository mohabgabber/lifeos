package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func profilePicture(t *testing.T, width, height int) string {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	data.WriteString("extra metadata")
	return base64.StdEncoding.EncodeToString(data.Bytes())
}

func TestProfileAvatarValidation(t *testing.T) {
	for _, invalid := range []string{"", "not base64", base64.StdEncoding.EncodeToString([]byte("<svg/>")), profilePicture(t, 4097, 1), strings.Repeat("A", 3<<20)} {
		if _, err := profileAvatar(invalid); err == nil {
			t.Fatal("accepted unsupported avatar")
		}
	}
	clean, err := profileAvatar(profilePicture(t, 800, 600))
	if err != nil || bytes.Contains(clean, []byte("extra metadata")) {
		t.Fatal("avatar metadata", err)
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(clean))
	if err != nil || config.Width != 512 || config.Height != 512 {
		t.Fatal(config, err)
	}
}

func TestProfilePhotoRefresh(t *testing.T) {
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	api := s.handler()
	stateFor := func(who, cursor string, version int) string {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/state?scope=mine&cursor="+cursor, nil)
		req.Header.Set("Authorization", "Bearer "+who)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		var current state
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &current) != nil || current.Sync == nil || current.Me.ID != who || current.Me.AvatarVersion != version {
			t.Fatalf("photo version %d not refreshed for %s (%d)", version, who, w.Code)
		}
		for _, m := range current.Members {
			if m.AvatarVersion != 0 {
				t.Fatal("member directory included someone's private photo version")
			}
		}
		return current.Sync.Cursor
	}
	before := stateFor("one", "", 0)
	if _, err := db.Exec("INSERT INTO lifeos_avatar(member,data) VALUES ('one',$1)", []byte{1}); err != nil {
		t.Fatal(err)
	}
	added := stateFor("one", before, 1)
	stateFor("two", "", 0)
	if _, err := db.Exec("UPDATE lifeos_avatar SET version=2,data=$1 WHERE member='one'", []byte{2}); err != nil {
		t.Fatal(err)
	}
	changed := stateFor("one", added, 2)
	if _, err := db.Exec("UPDATE lifeos_avatar SET version=3,data=NULL WHERE member='one'"); err != nil {
		t.Fatal(err)
	}
	stateFor("one", changed, 0)
}

func TestProfileEmailAndImage(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	const password = "sample-profile-password"
	ctx := t.Context()
	var messages []profileMail
	s := server{db: db, zone: time.UTC, origin: "https://example.test", passwordSlots: make(chan struct{}, 1),
		deliver: func(to, subject, body string) bool {
			messages = append(messages, profileMail{to, subject, body})
			return len(messages) > 1
		}}
	if _, err := db.Exec("UPDATE members SET hash=$1 WHERE id='one'", s.hash(password, randomID())); err != nil {
		t.Fatal(err)
	}
	api := s.handler()
	call := func(route, user string, input any, status int) profileInfo {
		t.Helper()
		method := "POST"
		if input == nil {
			method = "GET"
		}
		raw, _ := json.Marshal(input)
		r := httptest.NewRequest(method, profileRoot+route, bytes.NewReader(raw))
		r.Header.Set("X-Ledger", "1")
		if user != "" {
			r.Header.Set("Authorization", "Bearer "+user)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s wanted %d got %d %s", route, status, w.Code, w.Body)
		}
		var result profileInfo
		if route == "/avatar" && method == "GET" && status == 200 {
			if _, err := jpeg.DecodeConfig(w.Body); err != nil {
				t.Fatal(err)
			}
			return result
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	call("", "", nil, 401)
	call("/avatar", "one", profileInput{Image: profilePicture(t, 8, 8)}, 400)
	loaded := call("/avatar", "one", profileInput{Image: profilePicture(t, 8, 8), Password: password}, 200)
	if !loaded.HasAvatar || loaded.AvatarVersion != 1 {
		t.Fatal(loaded)
	}
	call("/avatar", "one", nil, 200)
	call("/avatar", "two", nil, 404)
	removed := call("/avatar", "one", profileInput{Remove: true, Password: password}, 200)
	if removed.HasAvatar || removed.AvatarVersion != 2 {
		t.Fatal(removed)
	}
	call("/avatar", "one", nil, 404)
	call("/email/start", "one", profileInput{Email: "b@example.test", Password: password}, 409)
	input := profileInput{Email: "new@example.test", Password: password}
	begin := call("/email/start", "one", input, 200)
	if begin.Email != "a@example.test" || begin.Pending == nil || begin.Pending.Email != input.Email || begin.Pending.Delivery != "queued" {
		t.Fatal(begin)
	}
	if err := s.deliverProfileMail(ctx); err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].To != input.Email {
		t.Fatal(messages)
	}
	old := strings.TrimPrefix(messages[0].Body, s.origin+"/#verify-email=")
	var encrypted []byte
	if err := db.QueryRow("SELECT encrypted FROM lifeos_mail_outbox WHERE attempts=1 AND next_attempt>now()").Scan(&encrypted); err != nil ||
		bytes.Contains(encrypted, []byte(old)) || bytes.Contains(encrypted, []byte(input.Email)) {
		t.Fatal("unencrypted or missing retry", err)
	}
	call("/email/start", "one", input, 200)
	call("/email/confirm", "", profileInput{Token: old}, 400)
	if err := s.deliverProfileMail(ctx); err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 || messages[1].To != input.Email {
		t.Fatal(messages)
	}
	if profile := call("", "one", nil, 200); profile.Pending == nil || profile.Pending.Delivery != "sent" {
		t.Fatal(profile)
	}
	token := strings.TrimPrefix(messages[1].Body, s.origin+"/#verify-email=")
	call("/email/confirm", "", profileInput{Token: token}, 200)
	call("/email/confirm", "", profileInput{Token: token}, 400)
	call("", "one", nil, 401)
	call("", "two", nil, 200)
	if err := s.deliverProfileMail(ctx); err != nil {
		t.Fatal(err)
	}
	if len(messages) != 3 || messages[2].To != "a@example.test" || strings.Contains(messages[2].Body, token) {
		t.Fatal("missing or unsafe previous-address notice")
	}
	var updated string
	if err := db.QueryRow("SELECT email FROM members WHERE id='one'").Scan(&updated); err != nil || updated != input.Email {
		t.Fatal(updated, err)
	}
}

func TestProfileInvitationRetry(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	ctx := t.Context()
	var delivered int
	s := server{db: db, origin: "https://example.test", deliver: func(_, _, _ string) bool { delivered++; return true }}
	prepare := func(id, email string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO links(id,digest,kind,email,expires) VALUES($1,$2,'invite',$3,now()+interval '1 hour')`, id, digest(id), email); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO lifeos_invite(link,restricted,finance_enabled,delivery) VALUES($1,false,true,'failed')`, id); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := s.queueInviteRetry(ctx, id, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	prepare("new", "new@example.test")
	prepare("replaced", "old@example.test")
	prepare("removed", "removed@example.test")
	prepare("member", "b@example.test")
	if _, err := db.Exec("DELETE FROM links WHERE id='removed'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE links SET digest=$1 WHERE id='replaced'", digest("another")); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	first, err := s.reserveProfileMail(ctx)
	if err != nil || first.hash != digest("new") {
		t.Fatal("expected one valid job", err)
	}
	if next, e := s.reserveProfileMail(ctx); e != nil || next.id != "" {
		t.Fatal("duplicate claim", e)
	}
	if _, err = db.Exec("UPDATE lifeos_mail_outbox SET lease_until=now()-interval '1 minute'"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = s.deliverProfileMail(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if delivered != 1 {
		t.Fatal("sent wrong number of emails", delivered)
	}
	var state string
	if err = db.QueryRow("SELECT delivery FROM lifeos_invite WHERE link='new'").Scan(&state); err != nil || state != "sent" {
		t.Fatal(state, err)
	}
}

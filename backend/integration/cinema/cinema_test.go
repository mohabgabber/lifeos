package cinema

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"lifeos/backend"
	cinemamodel "lifeos/backend/cinema/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"lifeos/backend/music"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCinemaScopesAndRanges(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	t.Setenv("LIFEOS_CINEMA_SOURCES", "")
	t.Setenv("LIFEOS_TRANSMISSION_ENABLED", "")
	t.Setenv("LIFEOS_CINEMA_WORKER", "")
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, PasswordSlots: make(chan struct{}, 2), Zone: time.UTC}
	api := backend.Handler(&s)
	password := platform.RandomID()
	if _, err := db.Exec("UPDATE members SET hash=$1 WHERE id='one'", s.Hash(password, platform.RandomID())); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO sessions VALUES($1,'one',now()+interval '1 hour')", platform.Digest("tablet")); err != nil {
		t.Fatal(err)
	}
	type obj = map[string]any
	call := func(actor, action, grant string, body any, status int) obj {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", cinemamodel.CinemaRoot+action, bytes.NewReader(data))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("X-Cinema-Scope", "library")
		if grant != "" {
			r.Header.Set("X-Cinema-Scope", "personal")
			r.Header.Set("X-Cinema-Grant", grant)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: want %d got %d %.100s", action, status, w.Code, w.Body.String())
		}
		var out obj
		if err = json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	stream := func(actor, path string, status int) []byte {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", cinemamodel.CinemaChunk-9, cinemamodel.CinemaChunk+6))
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("range got %d, want %d", w.Code, status)
		}
		return w.Body.Bytes()
	}
	sequence := "Xy!+ " + platform.RandomID()
	create := obj{"sequence": sequence, "currentPassword": password, "pin": "127657", "confirmation": "127657"}
	recovery := call("one", "create", "", create, 200)["recovery"]
	for _, q := range []string{sequence[:len(sequence)-1], sequence + "!", strings.ToLower(sequence), "", sequence} {
		result := call("one", "challenge", "", obj{"sequence": q}, 200)
		if len(result) != 1 || result["match"] != (q == sequence) {
			t.Fatal("incorrect private challenge")
		}
	}
	if call("two", "challenge", "", obj{"sequence": sequence}, 200)["match"] == true {
		t.Fatal("challenge exposed across users")
	}
	call("one", "enter", "", obj{"sequence": sequence, "pin": "000000"}, 400)
	grant := call("one", "enter", "", create, 200)["grant"].(string)
	var sessionBound bool
	if err := db.QueryRow("SELECT g.expires=s.expires FROM cinema_grant g JOIN sessions s ON g.session_key=s.digest WHERE g.proof=$1", platform.Digest(grant)).Scan(&sessionBound); err != nil || !sessionBound {
		t.Fatal("private library should stay unlocked for this session", err)
	}
	call("tablet", "library", grant, obj{}, 423)
	call("two", "library", grant, obj{}, 423)
	content := bytes.Repeat([]byte{0x77}, cinemamodel.CinemaChunk+47)
	copy(content, []byte("\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42"))
	checksum := fmt.Sprintf("%x", sha256.Sum256(content))
	chunk := func(id, proof string, part, status int) {
		t.Helper()
		start := part * cinemamodel.CinemaChunk
		buf := content[start:min(start+cinemamodel.CinemaChunk, len(content))]
		r := httptest.NewRequest("POST", cinemamodel.CinemaRoot+"chunk", bytes.NewReader(buf))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer one")
		r.Header.Set("X-Upload", id)
		r.Header.Set("X-Offset", fmt.Sprint(start))
		r.Header.Set("X-Cinema-Scope", "library")
		if proof != "" {
			r.Header.Set("X-Cinema-Scope", "personal")
			r.Header.Set("X-Cinema-Grant", proof)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("part %d: got %d %.100s", part, w.Code, w.Body.String())
		}
	}
	upload := func(proof string) string {
		t.Helper()
		in := obj{"purpose": "video", "metadata": obj{"title": "Synthetic test reel", "kind": "Film", "age": 16}, "size": len(content), "fingerprint": "synthetic-file-01"}
		id := call("one", "begin", proof, in, 200)["id"].(string)
		chunk(id, proof, 1, 409)
		chunk(id, proof, 0, 200)
		saved := call("one", "begin", proof, in, 200)
		if saved["received"] != float64(cinemamodel.CinemaChunk) || saved["id"] != id {
			t.Fatal("upload did not resume")
		}
		chunk(id, proof, 1, 200)
		call("one", "finish", proof, obj{"id": id, "checksum": "wrong"}, 400)
		result := call("one", "finish", proof, obj{"id": id, "checksum": checksum}, 200)
		if result["duplicate"] != nil || result["checksum"] != checksum {
			t.Fatal("cross-scope duplicate or lost original")
		}
		return id
	}
	hidden := upload(grant)
	call("one", "catalog", grant, obj{"id": hidden}, 403)
	call("one", "catalog", "", obj{"id": hidden}, 404)
	call("one", "transfers", grant, obj{"transfer": obj{"action": "list"}}, 403)
	call("one", "render", grant, obj{"id": hidden, "quality": "adaptive"}, 503)
	if len(call("one", "library", "", obj{}, 200)["items"].([]any)) != 0 {
		t.Fatal("private material in library")
	}
	call("one", "stream", "", obj{"id": hidden}, 404)
	call("two", "stream", "", obj{"id": hidden}, 404)
	call("one", "metadata", grant, obj{"id": hidden, "version": 2, "shared": true, "confirm": true, "metadata": obj{"title": "exposure", "kind": "Film"}}, 403)
	path := call("one", "stream", grant, obj{"id": hidden}, 200)["path"].(string)
	if !bytes.Equal(stream("one", path, 206), content[cinemamodel.CinemaChunk-9:cinemamodel.CinemaChunk+7]) {
		t.Fatal("incorrect cross-part range")
	}
	stream("two", path, 404)
	stream("tablet", path, 404)
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Error("worker input interrupted")
		}
		http.Error(w, "bad video", 422)
	}))
	defer worker.Close()
	t.Setenv("LIFEOS_CINEMA_WORKER", worker.URL)
	t.Setenv("CINEMA_WORKER_KEY", platform.RandomID())
	call("one", "render", grant, obj{"id": hidden, "quality": "copy"}, 200)
	var render string
	f := cinemamodel.CinemaReader{Db: db, Ctx: t.Context(), Part: -1}
	if err := db.QueryRow("UPDATE cinema_renders SET state='working' WHERE object_id=$1 RETURNING id,ticket,session_key", hidden).Scan(&render, &f.Token, &f.Session); err != nil {
		t.Fatal(err)
	}
	if err := cinemamodel.RenderCinema(&s, &f, render, "copy"); err == nil {
		t.Fatal("accepted failed render")
	}
	if err := cinemamodel.StoreSegment(&s, &f, render, 0, 2, bytes.Repeat([]byte{71}, 188)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE cinema_renders SET state='ready' WHERE id=$1", render); err != nil {
		t.Fatal(err)
	}
	part := func(device, file string, status int) {
		t.Helper()
		req := httptest.NewRequest("GET", path+"/"+file, nil)
		req.Header.Set("Authorization", "Bearer "+device)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("playlist %s status %d, expected %d", file, w.Code, status)
		}
	}
	part("one", "copy.m3u8", 200)
	part("one", "copy.0.ts", 200)
	part("tablet", "copy.0.ts", 404)
	part("two", "copy.m3u8", 404)
	part("tablet", "compatible.0.ts", 404)
	part("two", "compatible.json", 404)
	part("one", "compatible.-1.ts", 404)
	privateLease := call("one", "lease", grant, obj{"id": hidden}, 200)
	if privateLease["playUntil"] != privateLease["expiresAt"] {
		t.Fatal("extended private playback")
	}
	if privateLease["key"] == nil {
		t.Fatal("no scoped download")
	}
	call("one", "leave", "", obj{}, 200)
	part("one", "compatible.m3u8", 404)
	part("one", "copy.m3u8", 404)
	part("one", "copy.0.ts", 404)
	stream("one", path, 404)
	call("one", "library", grant, obj{}, 423)
	call("one", "lease", grant, obj{"id": hidden}, 423)
	visible := upload("")
	desk := func(actor, mode string) []any {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/v1/library-desk", strings.NewReader(`{"mode":"`+mode+`","query":"synthetic"}`))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+actor)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		var d obj
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &d) != nil {
			t.Fatalf("library %s: %d %.100s", mode, w.Code, w.Body.String())
		}
		return d["hits"].([]any)
	}
	if hits := desk("one", "search"); len(hits) != 1 || hits[0].(obj)["id"] != visible {
		t.Fatalf("wrong search scope: %v", hits)
	}
	if len(desk("two", "search")) != 0 || len(desk("one", "shared")) != 0 {
		t.Fatal("exposed a private title")
	}
	desk("one", "recent")
	desk("one", "storage")
	if _, err := music.MusicMatchNext(&s, context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LIFEOS_CINEMA_CATALOG", "on")
	poster, _ := base64.StdEncoding.DecodeString(integrationfixtures.ProfilePicture(t, 180, 270))
	requests := 0
	s.CatalogRead = func(_ context.Context, url string, _ int64) ([]byte, error) {
		requests++
		switch url {
		case "https://v3-cinemeta.strem.io/catalog/movie/top/search=Synthetic%20test%20reel.json":
			return []byte(`{"metas":[{"id":"tt1234567","name":"Synthetic test reel","type":"movie","releaseInfo":"2014"}]}`), nil
		case "https://v3-cinemeta.strem.io/meta/movie/tt1234567.json":
			return []byte(`{"meta":{"id":"tt1234567","name":"Synthetic test reel","type":"movie","releaseInfo":"2014","description":"A synthetic synopsis","poster":"https://example.org/ignored"}}`), nil
		case "https://images.metahub.space/poster/medium/tt1234567/img":
			return poster, nil
		default:
			return nil, cinemamodel.CatalogDown
		}
	}
	call("two", "catalog", "", obj{"id": visible}, 404)
	call("one", "catalog", "", obj{"id": visible, "collection": obj{"id": "bogus"}}, 404)
	if requests != 0 {
		t.Fatal("inaccessible title sent to catalog")
	}
	for _, actor := range []string{"one", "tablet"} {
		match := call(actor, "catalog", "", obj{"id": visible}, 200)
		if match["description"] != "A synthetic synopsis" || match["image"] == nil {
			t.Fatal("missing catalog match")
		}
	}
	if requests != 3 {
		t.Fatalf("expected one search, synopsis and poster, got %d requests", requests)
	}
	var stored []byte
	if e := db.QueryRow("SELECT payload FROM cinema_catalog_cache WHERE owner='one'").Scan(&stored); e != nil || bytes.Contains(stored, []byte("synthetic synopsis")) {
		t.Fatal("catalog result missing or unsealed")
	}
	t.Setenv("LIFEOS_CINEMA_CATALOG", "off")
	if hit := call("one", "catalog", "", obj{"id": visible}, 200); len(hit) != 0 {
		t.Fatal("catalog disabled but still used")
	}
	lease := call("one", "lease", "", obj{"id": visible}, 200)
	sessionEnd, _ := time.Parse(time.RFC3339Nano, lease["playUntil"].(string))
	shortEnd, _ := time.Parse(time.RFC3339Nano, lease["expiresAt"].(string))
	if !sessionEnd.After(shortEnd) || sessionEnd.After(time.Now().Add(6*time.Hour)) {
		t.Fatal("unexpected offline playback duration")
	}
	ticket := call("one", "stream", "", obj{"id": visible}, 200)
	renew := obj{"id": visible, "path": ticket["path"]}
	if result := call("one", "stream", "", renew, 200); result["path"] != ticket["path"] {
		t.Fatal("changed playback URL")
	}
	call("tablet", "stream", "", renew, 404)
	stream("one", ticket["path"].(string), 206)
	call("two", "stream", "", obj{"id": visible}, 404)
	call("one", "metadata", "", obj{"id": visible, "version": 2, "shared": true, "confirm": true, "metadata": obj{"title": "Updated reel", "kind": "Film", "age": 16}}, 403)
	call("one", "metadata", "", obj{"id": visible, "version": 2, "metadata": obj{"title": "Updated reel", "kind": "Film", "age": 16}}, 200)
	parent := call("one", "library", "", obj{}, 200)["shelves"].([]any)[0].(obj)
	call("one", "layout", "", obj{"operation": "share", "version": parent["revision"], "shelf": parent, "shared": true, "confirm": true}, 200)
	if len(desk("one", "shared")) != 1 {
		t.Fatal("missing shared parent")
	}
	shared := call("two", "stream", "", obj{"id": visible}, 200)["path"].(string)
	stream("two", shared, 206)
	call("two", "progress", "", obj{"id": visible, "playing": true, "progress": obj{"position": 10, "duration": 70, "captionOffset": 1.25}}, 200)
	own := call("one", "library", "", obj{}, 200)["items"].([]any)[0].(obj)
	if own["progress"].(obj)["position"] != float64(0) {
		t.Fatal("combined different viewers' history")
	}
	handoff := func(actor string) obj {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/v1/continue-cinema", strings.NewReader("{}"))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+actor)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		var got obj
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatalf("handoff %d %.100s", w.Code, w.Body.String())
		}
		return got
	}
	progress := func(user, op string, position int) obj {
		return call(user, "progress", "", obj{"id": visible, "operation": op, "playing": true, "progress": obj{"position": position, "duration": 70}}, 200)
	}
	progress("one", "start", 16)
	if len(handoff("one")) != 0 || len(handoff("two")) != 0 || handoff("tablet")["position"] != float64(16) {
		t.Fatal("incorrect device or household scope")
	}
	progress("tablet", "start", 18)
	if progress("one", "watch", 20)["moved"] != true || handoff("one")["position"] != float64(18) {
		t.Fatal("original device overwrote playback")
	}
	progress("tablet", "pause", 21)
	if offer := handoff("one"); offer["position"] != float64(21) || offer["playing"] != false || len(handoff("tablet")) != 0 || len(handoff("two")) != 0 {
		t.Fatal("incorrect paused handoff", offer)
	}
	if _, err := s.Db.Exec("UPDATE lifeos_playing SET changed=now()-interval '31 minutes' WHERE item=$1", visible); err != nil {
		t.Fatal(err)
	}
	if len(handoff("one")) != 0 {
		t.Fatal("expired handoff")
	}
	progress("one", "start", 25)
	call("one", "policy", "", obj{"member": "two", "age": 12, "quotaMB": 5, "enabled": true, "version": 0}, 200)
	stream("two", shared, 404)
	call("two", "stream", "", obj{"id": visible}, 404)
	call("one", "remove", "", obj{"id": visible, "version": 4}, 200)
	call("one", "stream", "", obj{"id": visible}, 404)
	call("one", "restore", "", obj{"id": visible, "version": 5}, 200)
	call("one", "stream", "", obj{"id": visible}, 200)
	call("one", "pin", "", obj{"pin": "824174", "confirmation": "824174", "currentPassword": password}, 200)
	if len(handoff("tablet")) != 0 {
		t.Fatal("protected title disclosed")
	}
	call("one", "lock", "", obj{}, 200)
	call("one", "library", "", obj{}, 423)
	call("one", "unlock", "", obj{"pin": "824174"}, 200)
	call("one", "stream", "", obj{"id": hidden}, 404)
	create["recovery"] = recovery
	create["sequence"] = platform.RandomID()
	call("one", "recover", "", create, 200)
	call("one", "recover", "", create, 403)
	for i := 0; i < 4; i++ {
		call("one", "enter", "", obj{"sequence": sequence, "pin": "000000"}, 400)
	}
	call("one", "enter", "", create, 429)
	var encrypted []byte
	if err := db.QueryRow("SELECT metadata FROM cinema_objects WHERE id=$1", hidden).Scan(&encrypted); err != nil || bytes.Contains(encrypted, []byte("Synthetic")) {
		t.Fatal("plaintext metadata")
	}
	if _, err := cinemamodel.CinemaCrypt("one", false, "metadata/"+hidden, encrypted, false); err == nil {
		t.Fatal("opened protected metadata in regular scope")
	}
	if _, err := cinemamodel.CinemaCrypt("two", true, "metadata/"+hidden, encrypted, false); err == nil {
		t.Fatal("opened another member's metadata")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "movie.mp4"), content, 0600); err != nil {
		t.Fatal(err)
	}
	source, _ := json.Marshal([]cinemamodel.CinemaSource{{Name: "home", Member: "one", Mount: root}})
	t.Setenv("LIFEOS_CINEMA_SOURCES", string(source))
	listing := call("one", "preview", "", obj{"source": "home"}, 200)["items"].([]any)
	if len(listing) != 1 {
		t.Fatal("invalid source preview")
	}
	call("one", "preview", "", obj{"source": "home", "path": "../"}, 400)
	call("two", "preview", "", obj{"source": "home"}, 403)
}

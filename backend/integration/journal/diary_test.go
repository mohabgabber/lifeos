package journal

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/png"
	"io"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"lifeos/backend/journal"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDiaryPrivateAttachments(t *testing.T) {
	s, call := integrationfixtures.DiaryFixture(t)
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 32, 32))); err != nil {
		t.Fatal(err)
	}
	upload := platform.Fields{"mime": "image/png", "bytes": imageData.Bytes()}
	imageID := call("two", "diary/upload", upload, 200)["id"]
	media := platform.Fields{"id": imageID}
	call("two", "diary/transcribe", media, 400)
	call("one", "diary/media", media, 404)
	call("one", "diary/discard", media, 404)
	call("two", "diary/upload", platform.Fields{"mime": "image/png", "bytes": []byte("invalid")}, 400)
	if got := call("two", "diary/media", media, 200)["bytes"]; got != base64.StdEncoding.EncodeToString(imageData.Bytes()) {
		t.Fatal("wrong image")
	}
	at := time.Date(2025, 5, 1, 20, 0, 0, 0, time.UTC).UnixMilli()
	first := platform.Fields{"at": at, "day": "2025-05-01", "text": "My private entry", "media": []any{imageID}, "refs": []platform.Fields{{"app": "daily", "title": "Focus", "detail": "40 min"}}}
	call("one", "diary/save", first, 404)
	res := call("two", "diary/save", first, 200)
	call("two", "diary/save", first, 409)
	call("two", "diary/discard", media, 400)
	call("two", "diary/save", platform.Fields{"at": at + 1000, "day": "2025-05-01", "text": "A second thought"}, 200)
	if got := call("one", "diary/list", platform.Fields{}, 200)["items"].([]any); len(got) != 0 {
		t.Fatal("household owner can read entries")
	}
	items := call("two", "diary/list", platform.Fields{}, 200)["items"].([]any)
	if len(items) != 2 || items[0].(platform.Fields)["text"] != "A second thought" || items[1].(platform.Fields)["day"] != "2025-05-01" {
		t.Fatal(items)
	}
	first["id"] = res["id"]
	first["version"] = 1
	call("one", "diary/erase", first, 404)
	if _, err := s.Db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('two','diary','test')"); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"save", "list", "erase", "transcribe", "upload", "media", "discard"} {
		call("two", "diary/"+op, media, 423)
	}
	call("two", "listen", platform.Fields{"app": "diary", "voice": "ljspeech", "text": "Testing", "source": res["id"]}, 423)
	if _, err := s.Db.Exec("DELETE FROM lifeos_app_lock WHERE app='diary'"); err != nil {
		t.Fatal(err)
	}
	first["text"] = "Revised"
	first["media"] = []string{}
	call("two", "diary/save", first, 200)
	call("two", "diary/save", first, 409)
	call("two", "diary/media", media, 404)
	call("two", "diary/erase", platform.Fields{"id": res["id"], "version": 2}, 200)
}

func TestDiaryVoiceTranscription(t *testing.T) {
	s, call := integrationfixtures.DiaryFixture(t)
	pcm := make([]byte, 44+platform.AppChunk+32000)
	copy(pcm, "RIFF")
	copy(pcm[8:], "WAVEfmt ")
	copy(pcm[36:], "data")
	for offset, value := range map[int]int{4: len(pcm) - 8, 16: 16, 24: 16000, 28: 32000, 40: len(pcm) - 44} {
		binary.LittleEndian.PutUint32(pcm[offset:], uint32(value))
	}
	pcm[20], pcm[22], pcm[32], pcm[34] = 1, 1, 2, 16
	for j := 44; j < len(pcm); j += 2 {
		binary.LittleEndian.PutUint16(pcm[j:], uint16(j*j))
	}
	packed := journal.DiaryCompress(pcm)
	if len(packed) >= len(pcm) {
		t.Fatal("expected smaller file")
	}
	restored, err := journal.DiaryRestore(packed)
	if err != nil || !bytes.Equal(restored, pcm) {
		t.Fatal("lossy PCM", err)
	}
	if _, err = journal.DiaryRestore(packed[:len(packed)-1]); err == nil {
		t.Fatal("accepted truncated audio")
	}
	audio := call("two", "diary/upload", platform.Fields{"mime": "audio/wav", "bytes": pcm}, 200)
	id := audio["id"]
	t.Setenv("DIARY_STT_URL", "")
	res := call("two", "diary/save", platform.Fields{"day": "2025-01-02", "at": time.Date(2025, 1, 2, 16, 0, 0, 0, time.UTC).UnixMilli(), "media": []any{id}}, 200)
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Equal(got, pcm) || r.Header.Get("Content-Type") != "audio/wav" || r.Header.Get("Authorization") != "" {
			t.Error("bad worker request")
		}
		if r.URL.Path == "/offline" {
			w.WriteHeader(503)
			return
		}
		platform.SendJSON(w, 200, platform.Fields{"text": "Private conversation"})
	}))
	defer mock.Close()
	req := platform.Fields{"id": id}
	t.Setenv("DIARY_STT_URL", "")
	call("two", "diary/transcribe", req, 503)
	t.Setenv("DIARY_STT_URL", mock.URL)
	call("one", "diary/transcribe", req, 404)
	for i := 0; i < 2; i++ {
		if call("two", "diary/transcribe", req, 200)["status"] != "queued" {
			t.Fatal("not queued")
		}
	}
	ctx := context.Background()
	if _, err := journal.DiarySpeech(s, ctx, "http://outside.invalid/transcribe", "two", id.(string)); err != platform.Forbidden {
		t.Fatal("unexpected remote transcription destination")
	}
	if !journal.DiaryJob(s, ctx, mock.URL+"/offline") || call("two", "diary/transcribe", req, 200)["status"] != "failed" {
		t.Fatal("failure state")
	}
	call("two", "diary/transcribe", platform.Fields{"id": id, "retry": true}, 200)
	if !journal.DiaryJob(s, ctx, mock.URL) || journal.DiaryJob(s, ctx, mock.URL) {
		t.Fatal("expected exactly one job")
	}
	result := call("two", "diary/transcribe", req, 200)
	if result["text"] != "Private conversation" || result["status"] != "ready" {
		t.Fatal(result)
	}
	page := call("two", "diary/list", platform.Fields{}, 200)["items"].([]any)
	if len(page) != 1 || page[0].(platform.Fields)["transcript"] != "Private conversation" {
		t.Fatal("generated transcript not listed")
	}
	var sealed []byte
	if err := s.Db.QueryRow("SELECT sealed FROM lifeos_diary_transcription WHERE media=$1", id).Scan(&sealed); err != nil || bytes.Contains(sealed, []byte("Private conversation")) {
		t.Fatal("transcript should be sealed", err)
	}
	call("two", "diary/save", platform.Fields{"id": res["id"], "version": 1, "media": []any{id}, "transcript": "My edited transcript"}, 200)
	page = call("two", "diary/list", platform.Fields{}, 200)["items"].([]any)
	if len(page) != 1 || page[0].(platform.Fields)["transcript"] != "My edited transcript" {
		t.Fatal("manual transcript overwritten")
	}
	call("two", "diary/erase", platform.Fields{"id": res["id"], "version": 2}, 200)
	call("two", "diary/media", req, 404)
	var count int
	if err := s.Db.QueryRow("SELECT (SELECT count(*) FROM lifeos_diary_transcription)+(SELECT count(*) FROM lifeos_file_part WHERE app='diary')").Scan(&count); err != nil || count != 0 {
		t.Fatal(err, count)
	}
}

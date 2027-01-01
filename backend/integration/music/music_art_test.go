package music

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	"net/http/httptest"
	"testing"
)

func TestPodcastArtCache(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	var b bytes.Buffer
	if e := png.Encode(&b, image.NewGray(image.Rect(0, 0, 2000, 1000))); e != nil {
		t.Fatal(e)
	}
	data, e := musicmodel.CompactPodcastCover(t.Context(), b.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	cfg, e := jpeg.DecodeConfig(bytes.NewReader(data))
	if e != nil || cfg.Width != 512 || cfg.Height != 256 {
		t.Fatal(cfg, e)
	}
	if _, e := musicmodel.CompactPodcastCover(t.Context(), []byte("broken")); e == nil {
		t.Fatal("invalid cover")
	}
	s := platform.Server{Db: integrationfixtures.FinanceTestDatabase(t)}
	const url = "https://example.invalid/cover.png"
	cipher, e := platform.AppSeal("music", "one", "show-cover/show/"+platform.Digest(url), data, true)
	if e != nil || bytes.Contains(cipher, data) {
		t.Fatal("encrypt", e)
	}
	if _, e = s.Db.Exec("INSERT INTO lifeos_item(app,id,kind,owner,payload) VALUES('music','show','feed','one','')"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Db.Exec("INSERT INTO lifeos_show_cover(owner,item,cover) VALUES('one','show',$1)", cipher); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Db.Exec("INSERT INTO lifeos_podcast_ticket(session_key,item,token,expires) VALUES($1,'show',$2,now()+interval '1 hour')", platform.Digest("one"), platform.Digest("ticket")); e != nil {
		t.Fatal(e)
	}
	fetch := func(actor string) bool {
		w := httptest.NewRecorder()
		err := musicservice.PodcastCover(&s, w, httptest.NewRequest("GET", "/", nil), platform.Digest("ticket"), platform.Digest(actor), url)
		return err == nil && bytes.Equal(w.Body.Bytes(), data)
	}
	if !fetch("one") || fetch("two") {
		t.Fatal("cached access")
	}
	if _, e = s.Db.Exec("DELETE FROM lifeos_item WHERE app='music' AND id='show'"); e != nil {
		t.Fatal(e)
	}
	var count int
	if e = s.Db.QueryRow("SELECT count(*) FROM lifeos_show_cover").Scan(&count); e != nil || count != 0 || fetch("one") {
		t.Fatal("cache outlived feed", e)
	}
}

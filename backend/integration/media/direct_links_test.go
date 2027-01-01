package media

import (
	"context"
	"io"
	mediamodel "lifeos/backend/media/model"
	musicmodel "lifeos/backend/music/model"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestDirectFollow(t *testing.T) {
	for _, app := range []string{"music", "cinema"} {
		file := directFixture(app)
		calls := 0
		fetch := func(_ context.Context, o musicmodel.PodcastOrigin, h http.Header, read func(*http.Response) error) error {
			calls++
			if len(h) != 1 || h.Get("User-Agent") != "LifeOS Media Import" {
				t.Fatal("unexpected request headers")
			}
			res := directResponse(nil)
			switch o.URL {
			case "https://example.org/in":
				res.Header.Set("Refresh", "0;url=/page")
			case "https://example.org/page":
				u, _ := url.Parse("https://files.example.org/landing/start")
				res = directResponse([]byte(`<!DOCTYPE html><a href="token?c=ab&amp;d=ef" download>Save</a>`))
				res.Request = &http.Request{URL: u}
			case "https://files.example.org/landing/token?c=ab&d=ef":
				res = directResponse(file)
			default:
				t.Fatal("wrong hop")
			}
			return read(res)
		}
		err := mediamodel.FollowDirect(context.Background(), app, "https://example.org/in", http.Header{"User-Agent": {"LifeOS Media Import"}}, fetch, func(res *http.Response) error {
			size, e := mediamodel.ReadDirectMedia(app, res, int64(len(file)), func([]byte, int64) error { return nil })
			if size != int64(len(file)) {
				t.Fatal("lost bytes")
			}
			return e
		})
		if calls != 3 || err != nil {
			t.Fatal(calls, err)
		}
	}
}

func TestDirectFollowStopsLoops(t *testing.T) {
	count := 0
	err := mediamodel.FollowDirect(context.Background(), "music", "https://example.org/in", nil, func(_ context.Context, _ musicmodel.PodcastOrigin, _ http.Header, read func(*http.Response) error) error {
		count++
		res := directResponse(nil)
		res.Header.Set("Content-Type", "text/html")
		res.Body = io.NopCloser(strings.NewReader(`<a href="/in" download>Download</a>`))
		return read(res)
	}, func(*http.Response) error { t.Fatal("received a landing page"); return nil })
	if count != 1 || err != mediamodel.YoutubeError("landing") {
		t.Fatal(count, err)
	}
}

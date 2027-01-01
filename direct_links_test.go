package main

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestDirectLanding(t *testing.T) {
	base, _ := url.Parse("https://share.example/items/watch")
	for _, c := range []struct{ src, want string }{
		{`<a download href="../serve?a=1&amp;b=2">Save</a>`, "https://share.example/serve?a=1&b=2"},
		{`<a href="go"><span>Download now</span></a>`, "https://share.example/items/go"},
		{`<base href="https://cdn.example/"><a href="v.mp4">Open</a>`, "https://cdn.example/v.mp4"},
		{`<meta http-equiv="Refresh" content="0; URL='https://cdn.example/fast?a=b'">`, "https://cdn.example/fast?a=b"},
		{`<a href="two.mp4"></a><a href="one.mp4"></a>`, ""},
		{`<a href="/a" download></a><a href="/b" download></a>`, ""},
		{`<script>location.href="https://example.com/sample.mp4"</script>`, ""},
		{`<a download href="https://127.0.0.1/a.mp4"></a>`, ""},
		{`<a download href="http://host.example/a.mp4"></a>`, ""},
		{`<a href="https://test:pw@host.example/a.mp4">Download</a>`, ""},
		{`<form method="post" action="https://example.com/"><button>Download</button></form>`, ""},
		{`<a download href="file.mp4"></a>` + strings.Repeat(" ", 1<<20), ""},
	} {
		if got := downloadTarget("cinema", base, strings.NewReader(c.src)); got != c.want {
			t.Fatalf("got %q want %q", got, c.want)
		}
	}
}
func TestDirectFollow(t *testing.T) {
	for _, app := range []string{"music", "cinema"} {
		file := directFixture(app)
		calls := 0
		fetch := func(_ context.Context, o podcastOrigin, h http.Header, read func(*http.Response) error) error {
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
		err := followDirect(context.Background(), app, "https://example.org/in", http.Header{"User-Agent": {"LifeOS Media Import"}}, fetch, func(res *http.Response) error {
			size, e := readDirectMedia(app, res, int64(len(file)), func([]byte, int64) error { return nil })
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
	err := followDirect(context.Background(), "music", "https://example.org/in", nil, func(_ context.Context, _ podcastOrigin, _ http.Header, read func(*http.Response) error) error {
		count++
		res := directResponse(nil)
		res.Header.Set("Content-Type", "text/html")
		res.Body = io.NopCloser(strings.NewReader(`<a href="/in" download>Download</a>`))
		return read(res)
	}, func(*http.Response) error { t.Fatal("received a landing page"); return nil })
	if count != 1 || err != youtubeError("landing") {
		t.Fatal(count, err)
	}
}

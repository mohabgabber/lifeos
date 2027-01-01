package media

import (
	mediamodel "lifeos/backend/media/model"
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
		if got := mediamodel.DownloadTarget("cinema", base, strings.NewReader(c.src)); got != c.want {
			t.Fatalf("got %q want %q", got, c.want)
		}
	}
}

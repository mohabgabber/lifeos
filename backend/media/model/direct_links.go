package model

import (
	"bufio"
	"context"
	"golang.org/x/net/html"
	"io"
	musicmodel "lifeos/backend/music/model"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// Resolve landing pages outside the callback so each response closes and
// releases its slot before podcastRead validates and pins the next hop.
func FollowDirect(ctx context.Context, app, raw string, headers http.Header, fetch DirectFetch, receive func(*http.Response) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	visited := map[string]bool{}
	for range 4 {
		if visited[raw] {
			return YoutubeError("landing")
		}
		visited[raw] = true
		var next string
		err := fetch(ctx, musicmodel.PodcastOrigin{URL: raw}, headers, func(res *http.Response) error {
			if res.StatusCode != 200 || res.Header.Get("Content-Encoding") != "" || res.Header.Get("Content-Range") != "" {
				return YoutubeError("unavailable")
			}
			base, err := musicmodel.PodcastURL(raw)
			if err != nil {
				return err
			}
			if res.Request != nil && res.Request.URL != nil {
				base = res.Request.URL
			}
			kind, _, _ := strings.Cut(strings.ToLower(res.Header.Get("Content-Type")), ";")
			if kind == "" || kind == "application/octet-stream" || kind == "text/plain" {
				peek := bufio.NewReader(res.Body)
				timer := time.AfterFunc(90*time.Second, cancel)
				first, _ := peek.Peek(512)
				timer.Stop()
				res.Body = struct {
					io.Reader
					io.Closer
				}{peek, res.Body}
				if strings.HasPrefix(http.DetectContentType(first), "text/html") {
					kind = "text/html"
				}
			}
			refresh := refreshTarget(res.Header.Get("Refresh"))
			if kind != "text/html" && kind != "application/xhtml+xml" && refresh == "" {
				return receive(res)
			}
			timer := time.AfterFunc(25*time.Second, cancel)
			defer timer.Stop()
			if refresh != "" {
				next = directTarget(base, refresh)
			} else {
				next = DownloadTarget(app, base, res.Body)
			}
			if next == "" {
				return YoutubeError("landing")
			}
			return nil
		})
		if err != nil || next == "" {
			return err
		}
		raw = next
	}
	return YoutubeError("landing")
}

func directTarget(base *url.URL, value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "#") {
		return ""
	}
	u, err := base.Parse(value)
	if err != nil {
		return ""
	}
	u.Fragment = ""
	if _, err := DirectMediaJob("cinema", YoutubeInput{URL: u.String()}); err != nil {
		return ""
	}
	return u.String()
}

func refreshTarget(s string) string {
	_, value, ok := strings.Cut(s, ";")
	key, raw, hasURL := strings.Cut(value, "=")
	if !ok || !hasURL || !strings.EqualFold(strings.TrimSpace(key), "url") {
		return ""
	}
	return strings.Trim(strings.TrimSpace(raw), "'\x22")
}

// Prefer an automatic redirect, then an explicit download action, then a
// single matching media link. Never execute scripts, submit forms or guess
// between several files. Signed query strings stay in the request only.
func DownloadTarget(app string, base *url.URL, body io.Reader) string {
	const limit = 1 << 20
	r := &io.LimitedReader{R: body, N: limit + 1}
	z := html.NewTokenizer(r)
	var winner, anchor string
	rank := 0
	ambiguous := false
	offer := func(value string, priority int) {
		if priority < rank {
			return
		}
		href := directTarget(base, value)
		if href == "" {
			return
		}
		if priority > rank {
			winner, rank, ambiguous = href, priority, false
		} else if href != winner {
			ambiguous = true
		}
	}
	hasBase := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			if z.Err() != io.EOF || r.N == 0 || ambiguous {
				return ""
			}
			return winner
		case html.EndTagToken:
			tag, _ := z.TagName()
			if string(tag) == "a" {
				anchor = ""
			}
		case html.TextToken:
			if anchor != "" && strings.Contains(strings.ToLower(string(z.Text())), "download") {
				offer(anchor, 2)
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			token := z.Token()
			attrs := map[string]string{}
			for _, attr := range token.Attr {
				attrs[attr.Key] = attr.Val
			}
			switch token.Data {
			case "base":
				if !hasBase {
					target := directTarget(base, attrs["href"])
					if target == "" {
						return ""
					}
					base, _ = url.Parse(target)
					hasBase = true
				}
			case "meta":
				if strings.EqualFold(attrs["http-equiv"], "refresh") {
					offer(refreshTarget(attrs["content"]), 3)
				}
			case "a", "audio", "video", "source":
				value := attrs["src"]
				if token.Data == "a" {
					value = attrs["href"]
					anchor = value
					_, download := attrs["download"]
					if download || strings.Contains(strings.ToLower(attrs["title"]+" "+attrs["aria-label"]+" "+attrs["id"]+" "+attrs["class"]), "download") {
						offer(value, 2)
						continue
					}
				}
				u, err := url.Parse(value)
				if err != nil {
					continue
				}
				if token.Data == "a" && (strings.EqualFold(path.Base(u.Path), "download") || strings.Contains(strings.ToLower(u.Path), "/download/")) {
					offer(value, 2)
					continue
				}
				ext := strings.ToLower(path.Ext(u.Path))
				audio := app == "music"
				if (audio && (token.Data == "audio" || strings.HasPrefix(attrs["type"], "audio/") || strings.Contains("|.mp3|.m4a|.flac|.aac|.wav|.ogg|.opus|", "|"+ext+"|"))) ||
					(!audio && (token.Data == "video" || strings.HasPrefix(attrs["type"], "video/") || strings.Contains("|.mp4|.webm|.mov|.mkv|.avi|.m4v|.ogv|", "|"+ext+"|"))) {
					offer(value, 1)
				}
			}
		}
	}
}

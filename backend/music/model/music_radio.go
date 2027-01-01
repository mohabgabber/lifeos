package model

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"lifeos/backend/internal/platform"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type RadioRequest struct {
	Action, ID, URL, Name, Country, Language, Genre, Query, Directory string
	Minutes                                                           int
	Start                                                             int64
	Permitted                                                         bool
}

type RadioPick struct {
	Name          string `json:"name"`
	URL           string `json:"url_resolved"`
	Country       string `json:"country"`
	CountryCode   string `json:"countrycode"`
	LanguageCodes string `json:"languagecodes"`
	Tags          string `json:"tags"`
	Language      string `json:"language"`
	Codec         string `json:"codec"`
	Votes         int    `json:"votes"`
	HLS           int    `json:"hls"`
}

// Country, language and genre are independent in Radio Browser. Older saved
// stations only retain the name, country (artist) and genre.
var radioLabel = regexp.MustCompile(`(?i)\b(egypt(ian)?|arabic|arabophone|arabisch|arabe|masr|misr|nogoum|nogom|nile fm|nile radio)\b|العربية|عربي|مصر`)

var arabicCode = regexp.MustCompile(`(?i)(^|[,; /])(ar|ara|arb|arz)([-_][a-z]+)?($|[,; /])`)

var arabicScript = regexp.MustCompile(`\p{Arabic}`)

func ExcludedStation(s RadioPick) bool {
	country := strings.ToLower(strings.TrimSpace(s.Country))
	return strings.EqualFold(s.CountryCode, "EG") || country == "eg" || country == "egy" ||
		arabicCode.MatchString(s.LanguageCodes) || arabicCode.MatchString(s.Language) ||
		radioLabel.MatchString(strings.Join([]string{s.Country, s.Language, s.Name, s.Tags}, " ")) ||
		(s.Language == "" && s.LanguageCodes == "" && arabicScript.MatchString(s.Name))
}

func UnavailableStation(x platform.AppItem) bool {
	if x.Kind != "station" {
		return false
	}
	var r Recording
	if json.Unmarshal(x.Data, &r) != nil {
		return true
	}
	return ExcludedStation(RadioPick{Name: r.Title, Country: r.Artist, Tags: r.Genre, Language: r.RadioLanguage})
}

type OnAir struct {
	Title string    `json:"-"`
	At    time.Time `json:"-"`
}

var LiveTitles sync.Map

// ICY metadata is interleaved with encoded audio. Isolate it before
// streaming or recording so decoders only receive audio frames.
var streamTitle = regexp.MustCompile(`(?i)StreamTitle='(.*?)';`)

type radioBody struct {
	io.ReadCloser
	r          *bufio.Reader
	span, left int
	id         string
}

func (b *radioBody) Read(p []byte) (int, error) {
	if b.left == 0 {
		n, e := b.r.ReadByte()
		if e != nil {
			return 0, e
		}
		if n > 0 {
			buf := make([]byte, int(n)*16)
			if _, e = io.ReadFull(b.r, buf); e != nil {
				return 0, e
			}
			if m := streamTitle.FindSubmatch(buf); len(m) == 2 {
				LiveTitles.Store(b.id, OnAir{PodcastText(strings.ToValidUTF8(string(m[1]), ""), 250), time.Now()})
			}
		}
		b.left = b.span
	}
	n, e := b.r.Read(p[:min(b.left, len(p))])
	b.left -= n
	return n, e
}

func TuneRadio(res *http.Response, id string) error {
	mime := strings.ToLower(strings.Split(res.Header.Get("Content-Type"), ";")[0])
	if res.StatusCode != 200 || (!strings.HasPrefix(mime, "audio/") && mime != "application/ogg") || strings.Contains(mime, "mpegurl") {
		return platform.Bad("Use a direct MP3, AAC or Ogg radio stream")
	}
	res.ContentLength = -1
	res.Header.Del("Content-Length")
	res.Header.Del("Accept-Ranges")
	if raw := res.Header.Get("icy-metaint"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 1 || n > 16<<20 {
			return fmt.Errorf("invalid radio metadata interval")
		}
		res.Body = &radioBody{res.Body, bufio.NewReader(res.Body), n, n, id}
	}
	return nil
}

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type radioRequest struct {
	Action, ID, URL, Name, Country, Language, Genre, Query, Directory string
	Minutes                                                           int
	Start                                                             int64
	Permitted                                                         bool
}
type radioPick struct {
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

func excludedStation(s radioPick) bool {
	country := strings.ToLower(strings.TrimSpace(s.Country))
	return strings.EqualFold(s.CountryCode, "EG") || country == "eg" || country == "egy" ||
		arabicCode.MatchString(s.LanguageCodes) || arabicCode.MatchString(s.Language) ||
		radioLabel.MatchString(strings.Join([]string{s.Country, s.Language, s.Name, s.Tags}, " ")) ||
		(s.Language == "" && s.LanguageCodes == "" && arabicScript.MatchString(s.Name))
}

func unavailableStation(x appItem) bool {
	if x.Kind != "station" {
		return false
	}
	var r recording
	if json.Unmarshal(x.Data, &r) != nil {
		return true
	}
	return excludedStation(radioPick{Name: r.Title, Country: r.Artist, Tags: r.Genre, Language: r.RadioLanguage})
}

func browseStations(ctx context.Context, q radioRequest) ([]radioPick, error) {
	if q.Query == "" {
		q.Query = q.Name
	}
	if excludedStation(radioPick{Country: q.Country, Language: q.Language, Name: q.Query, Tags: q.Genre}) {
		return []radioPick{}, nil
	}
	v := url.Values{"limit": {"120"}, "order": {"clickcount"}, "reverse": {"true"}, "hidebroken": {"true"}}
	for k, x := range map[string]string{"country": q.Country, "language": q.Language, "tag": q.Genre, "name": q.Query} {
		if x = strings.TrimSpace(x); x != "" {
			v.Set(k, podcastText(x, 100))
		}
	}
	ctx, stop := context.WithTimeout(ctx, 12*time.Second)
	defer stop()
	for _, host := range []string{"de1", "at1", "nl1"} {
		var result []radioPick
		err := podcastRead(ctx, podcastOrigin{URL: "https://" + host + ".api.radio-browser.info/json/stations/search?" + v.Encode()}, http.Header{"Accept": {"application/json"}, "User-Agent": {"LifeOS Radio"}}, func(res *http.Response) error {
			if res.StatusCode != 200 {
				return errors.New("directory unavailable")
			}
			return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&result)
		})
		if err != nil {
			continue
		}
		out := []radioPick{}
		seen := map[string]bool{}
		for _, s := range result {
			if _, e := podcastURL(s.URL); e != nil || excludedStation(s) || seen[s.URL] || s.HLS != 0 || s.Name == "" {
				continue
			}
			seen[s.URL] = true
			s.Name = podcastText(s.Name, 140)
			s.Tags = podcastText(s.Tags, 100)
			out = append(out, s)
		}
		return out, nil
	}
	return nil, problem{503, "Radio directory unavailable. Saved stations still work."}
}

type onAir struct {
	title string
	at    time.Time
}

var liveTitles sync.Map

func radioAPI(a appRequest, q radioRequest) (any, error) {
	if a.Restricted {
		return nil, forbidden
	}
	switch q.Action {
	case "search":
		results, e := browseStations(a.ctx, q)
		return fields{"stations": results}, e
	case "save":
		raw := strings.TrimSpace(q.URL)
		u, e := podcastURL(raw)
		if e != nil {
			return nil, bad("Use a public HTTPS audio stream")
		}
		name := podcastText(q.Name, 140)
		if name == "" {
			name = u.Hostname()
		}
		if excludedStation(radioPick{Name: name, Country: q.Country, Language: q.Language, Tags: q.Genre}) {
			return nil, missing
		}
		x, e := a.personal("station", digest(raw))
		if e != nil {
			return nil, e
		}
		if x.Version > 0 && unavailableStation(x) {
			return nil, missing
		}
		if x.Version == 0 {
			origin, e := a.personal("origin", x.ID)
			if e != nil {
				return nil, e
			}
			if _, e = a.save(origin, podcastOrigin{URL: raw}); e != nil {
				return nil, e
			}
			_, e = a.save(x, recording{RadioLanguage: podcastText(q.Language, 100), musicTags: musicTags{Title: name, Artist: podcastText(q.Country, 80), Album: "Live radio", Genre: podcastText(q.Genre, 100)}})
		}
		return fields{"id": x.ID}, e
	case "jobs":
		return radioJobs(a)
	case "cancel":
		_, e := a.tx.ExecContext(a.ctx, "UPDATE radio_job SET state='cancelled' WHERE owner=$1 AND id=$2 AND state IN ('scheduled','recording')", a.ID, q.ID)
		return done, e
	}
	x, e := a.get(q.ID, false)
	if e != nil {
		return nil, e
	}
	if !x.Owned || x.Kind != "station" || q.Action != "remove" && unavailableStation(x) {
		return nil, missing
	}
	switch q.Action {
	case "now":
		if v, ok := liveTitles.Load(x.ID); ok && time.Since(v.(onAir).at) < 10*time.Minute {
			return fields{"song": v.(onAir).title}, nil
		}
		return fields{"song": ""}, nil
	case "remove":
		_, e := a.tx.ExecContext(a.ctx, "DELETE FROM radio_job WHERE owner=$1 AND station=$2", a.ID, x.ID)
		if e != nil {
			return nil, e
		}
		ref, _, e := podcastAddress(a, x.ID)
		if e != nil {
			return nil, e
		}
		if ref.Version > 0 {
			if e = a.erase(ref.ID, ref.Version); e != nil {
				return nil, e
			}
		}
		liveTitles.Delete(x.ID)
		return done, a.erase(x.ID, x.Version)
	case "record", "alarm":
		if q.Action == "record" && (!q.Permitted || q.Minutes < 1 || q.Minutes > 360) {
			return nil, bad("Confirm recording permission and choose up to six hours")
		}
		start := time.UnixMilli(q.Start)
		if q.Start <= 0 {
			start = time.Now()
		}
		if start.Before(time.Now().Add(-time.Minute)) || start.After(time.Now().Add(366*24*time.Hour)) {
			return nil, bad("Choose a future start time")
		}
		id := randomID()
		_, err := a.tx.ExecContext(a.ctx, "INSERT INTO radio_job(id,owner,station,kind,due,minutes) VALUES($1,$2,$3,$4,$5,$6)", id, a.ID, x.ID, q.Action, start, q.Minutes)
		return fields{"id": id}, err
	}
	return nil, missing
}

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
				liveTitles.Store(b.id, onAir{podcastText(strings.ToValidUTF8(string(m[1]), ""), 250), time.Now()})
			}
		}
		b.left = b.span
	}
	n, e := b.r.Read(p[:min(b.left, len(p))])
	b.left -= n
	return n, e
}
func tuneRadio(res *http.Response, id string) error {
	mime := strings.ToLower(strings.Split(res.Header.Get("Content-Type"), ";")[0])
	if res.StatusCode != 200 || (!strings.HasPrefix(mime, "audio/") && mime != "application/ogg") || strings.Contains(mime, "mpegurl") {
		return bad("Use a direct MP3, AAC or Ogg radio stream")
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

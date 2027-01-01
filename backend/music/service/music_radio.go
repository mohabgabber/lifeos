package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func browseStations(ctx context.Context, q musicmodel.RadioRequest) ([]musicmodel.RadioPick, error) {
	if q.Query == "" {
		q.Query = q.Name
	}
	if musicmodel.ExcludedStation(musicmodel.RadioPick{Country: q.Country, Language: q.Language, Name: q.Query, Tags: q.Genre}) {
		return []musicmodel.RadioPick{}, nil
	}
	v := url.Values{"limit": {"120"}, "order": {"clickcount"}, "reverse": {"true"}, "hidebroken": {"true"}}
	for k, x := range map[string]string{"country": q.Country, "language": q.Language, "tag": q.Genre, "name": q.Query} {
		if x = strings.TrimSpace(x); x != "" {
			v.Set(k, musicmodel.PodcastText(x, 100))
		}
	}
	ctx, stop := context.WithTimeout(ctx, 12*time.Second)
	defer stop()
	for _, host := range []string{"de1", "at1", "nl1"} {
		var result []musicmodel.RadioPick
		err := PodcastRead(ctx, musicmodel.PodcastOrigin{URL: "https://" + host + ".api.radio-browser.info/json/stations/search?" + v.Encode()}, http.Header{"Accept": {"application/json"}, "User-Agent": {"LifeOS Radio"}}, func(res *http.Response) error {
			if res.StatusCode != 200 {
				return errors.New("directory unavailable")
			}
			return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&result)
		})
		if err != nil {
			continue
		}
		out := []musicmodel.RadioPick{}
		seen := map[string]bool{}
		for _, s := range result {
			if _, e := musicmodel.PodcastURL(s.URL); e != nil || musicmodel.ExcludedStation(s) || seen[s.URL] || s.HLS != 0 || s.Name == "" {
				continue
			}
			seen[s.URL] = true
			s.Name = musicmodel.PodcastText(s.Name, 140)
			s.Tags = musicmodel.PodcastText(s.Tags, 100)
			out = append(out, s)
		}
		return out, nil
	}
	return nil, platform.Problem{Code: 503, Text: "Radio directory unavailable. Saved stations still work."}
}

func RadioAPI(a platform.AppRequest, q musicmodel.RadioRequest) (any, error) {
	if a.Restricted {
		return nil, platform.Forbidden
	}
	switch q.Action {
	case "search":
		results, e := browseStations(a.Ctx, q)
		return platform.Fields{"stations": results}, e
	case "save":
		raw := strings.TrimSpace(q.URL)
		u, e := musicmodel.PodcastURL(raw)
		if e != nil {
			return nil, platform.Bad("Use a public HTTPS audio stream")
		}
		name := musicmodel.PodcastText(q.Name, 140)
		if name == "" {
			name = u.Hostname()
		}
		if musicmodel.ExcludedStation(musicmodel.RadioPick{Name: name, Country: q.Country, Language: q.Language, Tags: q.Genre}) {
			return nil, platform.Missing
		}
		x, e := a.Personal("station", platform.Digest(raw))
		if e != nil {
			return nil, e
		}
		if x.Version > 0 && musicmodel.UnavailableStation(x) {
			return nil, platform.Missing
		}
		if x.Version == 0 {
			origin, e := a.Personal("origin", x.ID)
			if e != nil {
				return nil, e
			}
			if _, e = a.Save(origin, musicmodel.PodcastOrigin{URL: raw}); e != nil {
				return nil, e
			}
			_, e = a.Save(x, musicmodel.Recording{RadioLanguage: musicmodel.PodcastText(q.Language, 100), MusicTags: musicmodel.MusicTags{Title: name, Artist: musicmodel.PodcastText(q.Country, 80), Album: "Live radio", Genre: musicmodel.PodcastText(q.Genre, 100)}})
		}
		return platform.Fields{"id": x.ID}, e
	case "jobs":
		return musicmodel.RadioJobs(a)
	case "cancel":
		_, e := a.Tx.ExecContext(a.Ctx, "UPDATE radio_job SET state='cancelled' WHERE owner=$1 AND id=$2 AND state IN ('scheduled','recording')", a.ID, q.ID)
		return platform.Done, e
	}
	x, e := a.Get(q.ID, false)
	if e != nil {
		return nil, e
	}
	if !x.Owned || x.Kind != "station" || q.Action != "remove" && musicmodel.UnavailableStation(x) {
		return nil, platform.Missing
	}
	switch q.Action {
	case "now":
		if v, ok := musicmodel.LiveTitles.Load(x.ID); ok && time.Since(v.(musicmodel.OnAir).At) < 10*time.Minute {
			return platform.Fields{"song": v.(musicmodel.OnAir).Title}, nil
		}
		return platform.Fields{"song": ""}, nil
	case "remove":
		_, e := a.Tx.ExecContext(a.Ctx, "DELETE FROM radio_job WHERE owner=$1 AND station=$2", a.ID, x.ID)
		if e != nil {
			return nil, e
		}
		ref, _, e := musicmodel.PodcastAddress(a, x.ID)
		if e != nil {
			return nil, e
		}
		if ref.Version > 0 {
			if e = a.Erase(ref.ID, ref.Version); e != nil {
				return nil, e
			}
		}
		musicmodel.LiveTitles.Delete(x.ID)
		return platform.Done, a.Erase(x.ID, x.Version)
	case "record", "alarm":
		if q.Action == "record" && (!q.Permitted || q.Minutes < 1 || q.Minutes > 360) {
			return nil, platform.Bad("Confirm recording permission and choose up to six hours")
		}
		start := time.UnixMilli(q.Start)
		if q.Start <= 0 {
			start = time.Now()
		}
		if start.Before(time.Now().Add(-time.Minute)) || start.After(time.Now().Add(366*24*time.Hour)) {
			return nil, platform.Bad("Choose a future start time")
		}
		id := platform.RandomID()
		_, err := a.Tx.ExecContext(a.Ctx, "INSERT INTO radio_job(id,owner,station,kind,due,minutes) VALUES($1,$2,$3,$4,$5,$6)", id, a.ID, x.ID, q.Action, start, q.Minutes)
		return platform.Fields{"id": id}, err
	}
	return nil, platform.Missing
}

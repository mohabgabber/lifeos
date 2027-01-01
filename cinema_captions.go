package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type cinemaCueSource struct {
	Lang             string
	URL              string
	SubtitleFileName string
	MovieReleaseName string
	ReleaseFormat    string
	M                string
	Season           int
	Episode          int
}

var captionHost = regexp.MustCompile(`^subs[0-9]*\.strem\.io$`)
var captionURL = regexp.MustCompile(`^/en/download/subencoding-stremio-utf8/src-api/file/[0-9]+/?$`)
var cueLine = regexp.MustCompile(`^(\d{1,3}):([0-5]\d):([0-5]\d)[,.](\d{3})\s*-->\s*(\d{1,3}):([0-5]\d):([0-5]\d)[,.](\d{3})(?:\s+.*)?$`)
var cueMarkup = regexp.MustCompile(`<[^>]*>|\{\\[^}]*\}`)
var hiLabel = regexp.MustCompile(`(?i)(?:^|[. _-])(?:sdh|hi|cc|hearing.impaired)(?:$|[. _-])`)
var languageNames = map[string]string{"eng": "English", "ara": "Arabic", "fra": "French", "deu": "German", "spa": "Spanish", "ita": "Italian", "jpn": "Japanese", "kor": "Korean", "tur": "Turkish", "por": "Portuguese", "rus": "Russian", "hin": "Hindi", "zho": "Chinese", "nld": "Dutch"}

func captionLanguage(label string) string {
	text := " " + strings.ToLower(regexp.MustCompile(`[^\pL]+`).ReplaceAllString(label, " ")) + " "
	for k, v := range languageNames {
		if strings.Contains(text, " "+k+" ") || strings.Contains(text, " "+strings.ToLower(v)+" ") {
			return k
		}
	}
	if strings.Contains(text, " en ") {
		return "eng"
	}
	if strings.Contains(text, " ar ") || strings.Contains(text, "العربية") {
		return "ara"
	}
	return ""
}
func captionTime(m []string) int {
	n := 0
	for i, mul := range []int{3600000, 60000, 1000, 1} {
		v, _ := strconv.Atoi(m[i])
		n += v * mul
	}
	return n
}
func cueStamp(ms int) string {
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// Convert only plain timed text. Never pass provider CSS, remote references,
// HTML, positioning directives or invalid times through to either player.
func normalizeCaptions(body []byte, duration float64) ([]byte, error) {
	if len(body) > 2<<20 || !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		return nil, catalogDown
	}
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(strings.TrimPrefix(string(body), "\ufeff"), "\r\n", "\n"), "\r", "\n"), "\n")
	var out strings.Builder
	out.WriteString("WEBVTT\n\n")
	count, prev := 0, -1
	for i := 0; i < len(lines); i++ {
		m := cueLine.FindStringSubmatch(strings.TrimSpace(lines[i]))
		if m == nil {
			continue
		}
		a, b := captionTime(m[1:5]), captionTime(m[5:])
		if b <= a || a < prev || b > 48*3600000 || duration > 0 && float64(b) > duration*1000+math.Max(60000, duration*30) {
			return nil, catalogDown
		}
		text := []string{}
		for i++; i < len(lines) && strings.TrimSpace(lines[i]) != ""; i++ {
			line := strings.TrimSpace(cueMarkup.ReplaceAllString(lines[i], ""))
			if len(line) > 1800 || len(text) > 12 || strings.Contains(line, "-->") {
				return nil, catalogDown
			}
			if line != "" {
				text = append(text, html.EscapeString(html.UnescapeString(line)))
			}
		}
		if len(text) == 0 {
			continue
		}
		fmt.Fprintf(&out, "%s --> %s\n%s\n\n", cueStamp(a), cueStamp(b), strings.Join(text, "\n"))
		count++
		prev = a
		if out.Len() > 2<<20 || count > 24000 {
			return nil, catalogDown
		}
	}
	if count == 0 {
		return nil, catalogDown
	}
	return []byte(out.String()), nil
}
func candidateScore(c cinemaCueSource, x cinemaTitle, q cinemaQuery, slot cinemaSlot, opt cinemaOptions) int {
	u, e := url.Parse(c.URL)
	if e != nil || u.Scheme != "https" || !captionHost.MatchString(u.Host) || u.User != nil || u.RawQuery != "" || !captionURL.MatchString(u.EscapedPath()) {
		return -1
	}
	if q.Kind == "series" && (slot.Estimate || slot.Episode == 0 || c.Episode != slot.Episode || c.Season != slot.Season) {
		return -1
	}
	if q.Kind == "movie" && (c.Episode > 0 || c.Season > 0) {
		return -1
	}
	score := 1
	if c.M == "h" || c.M == "hash" {
		score += 200
	}
	if hiLabel.MatchString(c.SubtitleFileName) == opt.Hearing {
		score += 12
	}
	if catalogName(c.MovieReleaseName) == catalogName(x.Metadata.Title) {
		score += 60
	}
	t := strings.ToLower(x.Metadata.Title + " " + x.Metadata.Edition)
	r := strings.ToLower(c.MovieReleaseName + " " + c.ReleaseFormat + " " + c.SubtitleFileName)
	for _, term := range []string{"bluray", "webrip", "web-dl", "hdtv", "1080p", "720p", "2160p", "extended", "director", "theatrical", "remux"} {
		if strings.Contains(t, term) && strings.Contains(r, term) {
			score += 7
		}
	}
	return score
}
func (s *server) cinemaChunkBytes(ctx context.Context, x cinemaTitle, n int64) ([]byte, error) {
	var sealed []byte
	e := s.db.QueryRowContext(ctx, "SELECT data FROM cinema_chunks WHERE object_id=$1 AND part=$2", x.ID, n).Scan(&sealed)
	if e != nil {
		return nil, e
	}
	return cinemaPart(x.owner, false, x.ID, n, sealed, false)
}
func (s *server) mediaFingerprint(ctx context.Context, x cinemaTitle) string {
	if x.Size < 131072 {
		return ""
	}
	sum := uint64(x.Size)
	for _, off := range []int64{0, x.Size - 65536} {
		raw, e := s.cinemaChunkBytes(ctx, x, off/cinemaChunk)
		if e != nil {
			return ""
		}
		if off%cinemaChunk >= int64(len(raw)) {
			return ""
		}
		raw = raw[off%cinemaChunk:]
		if len(raw) < 65536 {
			b, e := s.cinemaChunkBytes(ctx, x, off/cinemaChunk+1)
			if e != nil {
				return ""
			}
			raw = append(raw, b...)
		}
		if len(raw) < 65536 {
			return ""
		}
		for i := 0; i < 65536; i += 8 {
			sum += binary.LittleEndian.Uint64(raw[i : i+8])
		}
	}
	return fmt.Sprintf("%016x", sum)
}

type captionData struct {
	Language, Source string
	Body             []byte
}

func providerText(ctx context.Context, src string, limit int64) ([]byte, error) {
	var raw []byte
	err := podcastRead(ctx, podcastOrigin{URL: src}, http.Header{"User-Agent": {"LifeOS Cinema"}, "Accept": {"application/json, text/vtt, text/plain, */*"}}, func(r *http.Response) error {
		if r.StatusCode == 429 || r.StatusCode == 503 {
			delay := time.Hour
			if n, e := strconv.Atoi(r.Header.Get("Retry-After")); e == nil && n > 0 && n < 86400 {
				delay = max(delay, time.Duration(n)*time.Second)
			} else if until, e := http.ParseTime(r.Header.Get("Retry-After")); e == nil {
				delay = max(delay, time.Until(until))
			}
			captionCooldown = time.Now().Add(delay)
			return catalogDown
		}
		if r.StatusCode != 200 || r.ContentLength > limit {
			return catalogDown
		}
		data, e := io.ReadAll(io.LimitReader(r.Body, limit+1))
		if e != nil || int64(len(data)) > limit {
			return catalogDown
		}
		raw = data
		return nil
	})
	return raw, err
}

// Only the single background worker calls the provider.
var captionCooldown time.Time

func remoteCaptions(ctx context.Context, read catalogReader, imdb, hash string, q cinemaQuery, x cinemaTitle, slot cinemaSlot, opt cinemaOptions, want []string, duration float64) []captionData {
	if !catalogID.MatchString(imdb) || len(want) == 0 || time.Now().Before(captionCooldown) {
		return nil
	}
	id := imdb
	if q.Kind == "series" {
		if slot.Estimate || slot.Episode == 0 {
			return nil
		}
		id += fmt.Sprintf(":%d:%d", slot.Season, slot.Episode)
	}
	addr := "https://opensubtitles-v3.strem.io/subtitles/" + q.Kind + "/" + id
	suffix := ""
	if hash != "" {
		suffix = fmt.Sprintf("/videoHash=%s&videoSize=%d", hash, x.Size)
	}
	var res struct{ Subtitles []cinemaCueSource }
	body, e := read(ctx, addr+suffix+".json", 4<<20)
	if e != nil || json.Unmarshal(body, &res) != nil || len(res.Subtitles) == 0 {
		if suffix == "" || time.Now().Before(captionCooldown) {
			return nil
		}
		body, e = read(ctx, addr+".json", 4<<20)
		if e != nil || json.Unmarshal(body, &res) != nil {
			return nil
		}
	}
	scores := map[string]int{}
	candidates := []cinemaCueSource{}
	for _, c := range res.Subtitles {
		if !slices.Contains(want, c.Lang) {
			continue
		}
		score := candidateScore(c, x, q, slot, opt)
		if score < 0 {
			continue
		}
		scores[c.URL] = score
		candidates = append(candidates, c)
	}
	sort.SliceStable(candidates, func(i, j int) bool { return scores[candidates[i].URL] > scores[candidates[j].URL] })
	found := []captionData{}
	for _, lang := range want {
		tries := 0
		for _, c := range candidates {
			if c.Lang != lang || tries >= 3 || ctx.Err() != nil || time.Now().Before(captionCooldown) {
				continue
			}
			tries++
			content, e := read(ctx, c.URL, 2<<20)
			if e != nil {
				continue
			}
			data, e := normalizeCaptions(content, duration)
			if e != nil {
				continue
			}
			label := "OpenSubtitles"
			if hiLabel.MatchString(c.SubtitleFileName) {
				label += " · CC"
			}
			found = append(found, captionData{lang, label, data})
			break
		}
	}
	return found
}

// Open a short-lived loopback range reader for FFmpeg. The raw video is
// never written to disk, exposed to the client or sent to a caption provider.
type scanReader struct {
	hidden bool
	ctx    context.Context
	s      *server
	x      cinemaTitle
	part   int64
	buf    []byte
}

func (f *scanReader) ReadAt(p []byte, off int64) (int, error) {
	total := 0
	for len(p) > 0 {
		if off < 0 || off >= f.x.Size {
			return total, io.EOF
		}
		if f.ctx.Err() != nil {
			return total, f.ctx.Err()
		}
		n := off / cinemaChunk
		if n != f.part || f.buf == nil {
			var b []byte
			var e error
			if f.hidden {
				var sealed []byte
				e = f.s.db.QueryRowContext(f.ctx, "SELECT c.data FROM cinema_chunks c JOIN cinema_objects o ON o.id=c.object_id WHERE c.object_id=$1 AND c.part=$2 AND o.owner=$3 AND o.concealed AND o.state='ready' AND o.purpose='video'", f.x.ID, n, f.x.owner).Scan(&sealed)
				if e == nil {
					b, e = cinemaPart(f.x.owner, true, f.x.ID, n, sealed, false)
				}
			} else {
				b, e = f.s.cinemaChunkBytes(f.ctx, f.x, n)
			}
			if e != nil {
				return total, e
			}
			f.buf = b
			f.part = n
		}
		at := off % cinemaChunk
		if at >= int64(len(f.buf)) {
			return total, io.ErrUnexpectedEOF
		}
		count := copy(p, f.buf[at:])
		total += count
		p = p[count:]
		off += int64(count)
	}
	return total, nil
}
func movieProbe(ctx context.Context, binary string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = []string{"LANG=C", "AV_LOG_FORCE_NOCOLOR=1"}
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	body, e := io.ReadAll(io.LimitReader(pipe, (2<<20)+1))
	_ = pipe.Close()
	if err := cmd.Wait(); err != nil || len(body) > 2<<20 {
		return nil, catalogDown
	}
	return body, e
}
func (s *server) embeddedCaptions(ctx context.Context, x cinemaTitle, want []string, opt cinemaOptions) ([]captionData, float64) {
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return nil, 0
	}
	path := "/" + randomID()
	srv := &http.Server{ReadHeaderTimeout: 4 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path || r.Method != "GET" || ctx.Err() != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", x.Mime)
		http.ServeContent(w, r, "video", time.Time{}, io.NewSectionReader(&scanReader{ctx: ctx, s: s, x: x}, 0, x.Size))
	})}
	go func() { _ = srv.Serve(listener) }()
	defer srv.Close()
	input := "http://" + listener.Addr().String() + path
	format := "matroska"
	if x.Mime == "video/mp4" {
		format = "mov"
	}
	base := []string{"-v", "error", "-protocol_whitelist", "http,tcp", "-f", format, "-probesize", "2097152", "-analyzeduration", "3000000", "-i", input}
	probe, cancel := context.WithTimeout(ctx, 18*time.Second)
	data, e := movieProbe(probe, "ffprobe", append(base, "-select_streams", "s", "-show_entries", "format=duration:stream=index,codec_name:stream_tags=language,title:stream_disposition=hearing_impaired,forced", "-of", "json")...)
	cancel()
	var info struct {
		Format  struct{ Duration string }
		Streams []struct {
			Index       int
			Codec       string `json:"codec_name"`
			Tags        struct{ Language, Title string }
			Disposition struct {
				HI     int `json:"hearing_impaired"`
				Forced int
			}
		}
	}
	if e != nil || json.Unmarshal(data, &info) != nil {
		return nil, 0
	}
	duration, _ := strconv.ParseFloat(info.Format.Duration, 64)
	out := []captionData{}
	for _, lang := range want {
		selected := -1
		for _, v := range info.Streams {
			if !slices.Contains([]string{"subrip", "ass", "ssa", "mov_text", "webvtt", "text"}, v.Codec) || v.Disposition.Forced != 0 {
				continue
			}
			if captionLanguage(v.Tags.Language+" "+v.Tags.Title) != lang {
				continue
			}
			selected = v.Index
			if (v.Disposition.HI != 0) == opt.Hearing {
				break
			}
		}
		if selected < 0 {
			continue
		}
		raw, err := movieProbe(ctx, "ffmpeg", append(base, "-nostdin", "-map", fmt.Sprintf("0:%d", selected), "-c:s", "webvtt", "-f", "webvtt", "pipe:1")...)
		if err != nil {
			continue
		}
		cues, err := normalizeCaptions(raw, duration)
		if err == nil {
			out = append(out, captionData{lang, "Embedded", cues})
		}
	}
	return out, duration
}
func missingCaptions(opt cinemaOptions, captions []captionData) []string {
	want := []string{}
	for _, lang := range []string{opt.Primary, opt.Secondary} {
		if lang != "" && !slices.ContainsFunc(captions, func(c captionData) bool { return c.Language == lang }) {
			want = append(want, lang)
		}
	}
	return want
}
func knownCaptions(ctx context.Context, tx *sql.Tx, x cinemaTitle) ([]captionData, error) {
	var out []captionData
	for _, id := range x.Metadata.Captions {
		var buf []byte
		if e := tx.QueryRowContext(ctx, "SELECT metadata FROM cinema_objects WHERE id=$1 AND owner=$2 AND purpose='captions' AND NOT concealed AND state='ready'", id, x.owner).Scan(&buf); e != nil {
			return nil, e
		}
		data, e := cinemaCrypt(x.owner, false, "metadata/"+id, buf, false)
		if e != nil {
			return nil, e
		}
		var m cinemaMeta
		if e = json.Unmarshal(data, &m); e != nil {
			return nil, e
		}
		lang := m.Language
		if !validLang(lang) {
			lang = captionLanguage(m.Title)
		}
		out = append(out, captionData{lang, "", nil})
	}
	return out, nil
}
func saveCaption(ctx context.Context, tx *sql.Tx, a cinemaActor, x *cinemaTitle, c captionData) error {
	if len(x.Metadata.Captions) >= 30 || len(c.Body) == 0 {
		return catalogDown
	}
	begin, e := cinemaBegin(ctx, tx, a, cinemaInput{Purpose: "captions", Size: int64(len(c.Body)), Fingerprint: "auto/" + randomID(), Metadata: cinemaMeta{Age: x.Metadata.Age, Kind: "Extra", Language: c.Language, Title: languageNames[c.Language] + " · " + c.Source}})
	if e != nil {
		return e
	}
	id := begin.(map[string]any)["id"].(string)
	for i := 0; i < len(c.Body); i += cinemaChunk {
		if _, e = cinemaWrite(ctx, tx, a, id, int64(i), c.Body[i:min(len(c.Body), i+cinemaChunk)]); e != nil {
			return e
		}
	}
	if _, e = cinemaFinish(ctx, tx, a, cinemaInput{ID: id, Confirm: true}); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO cinema_attachments(parent,asset) VALUES($1,$2)", x.ID, id); e != nil {
		return e
	}
	x.Metadata.Captions = append(x.Metadata.Captions, id)
	return nil
}
func (s *server) captionJob(ctx context.Context, owner, id string) (string, int, int, error) {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return "", 0, 0, e
	}
	defer tx.Rollback()
	member, e := backgroundMediaAccess(ctx, tx, owner, "cinema")
	if e != nil {
		return "private", 0, 1440, nil
	}
	a := youtubeActor(member)
	x, e := cinemaOne(ctx, tx, a, id, false)
	if e != nil || !x.Owned || x.State != "ready" || x.Purpose != "video" {
		return "private", 0, 1440, nil
	}
	q, slot, l, e := screenLookup(ctx, tx, a, x)
	if e != nil {
		return "", 0, 0, e
	}
	opt := l.Options
	if !opt.Auto || q.Name == "" || slot.Estimate || env("LIFEOS_CINEMA_CATALOG", "on") == "off" {
		return "skipped", x.Version, 10080, nil
	}
	known, e := knownCaptions(ctx, tx, x)
	if e != nil {
		return "", 0, 0, e
	}
	if e = tx.Rollback(); e != nil {
		return "", 0, 0, e
	}
	want := missingCaptions(opt, known)
	if len(want) == 0 {
		return "ready", x.Version, 43200, nil
	}
	var found []captionData
	var duration float64
	if opt.Embedded {
		tracks, seconds := s.embeddedCaptions(ctx, x, want, opt)
		duration = seconds
		found = append(found, tracks...)
	}
	want = missingCaptions(opt, append(known, found...))
	if len(want) > 0 {
		match, err := s.cachedCatalog(ctx, owner, q)
		if err == nil && match.IMDb != "" {
			read := providerText
			if s.catalogRead != nil {
				read = s.catalogRead
			}
			found = append(found, remoteCaptions(ctx, read, match.IMDb, s.mediaFingerprint(ctx, x), q, x, slot, opt, want, duration)...)
		}
	}
	want = missingCaptions(opt, append(known, found...))
	if len(want) > 0 && !opt.Embedded {
		tracks, _ := s.embeddedCaptions(ctx, x, want, opt)
		found = append(found, tracks...)
	}
	if len(found) > 0 {
		write, e := s.db.BeginTx(ctx, nil)
		if e != nil {
			return "", 0, 0, e
		}
		defer write.Rollback()
		if _, e = write.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951083)"); e != nil {
			return "", 0, 0, e
		}
		member, e = backgroundMediaAccess(ctx, write, owner, "cinema")
		if e != nil {
			return "", 0, 0, e
		}
		a = youtubeActor(member)
		current, e := cinemaOne(ctx, write, a, id, true)
		if e != nil || !current.Owned || current.State != "ready" || current.Version != x.Version {
			return "", 0, 0, catalogDown
		}
		query, position, plan, e := screenLookup(ctx, write, a, current)
		if e != nil || query != q || slot != position || plan.Revision != l.Revision {
			return "", 0, 0, catalogDown
		}
		for _, c := range found {
			if e = saveCaption(ctx, write, a, &current, c); e != nil {
				return "", 0, 0, e
			}
		}
		payload, e := cinemaMetaBytes(a, id, current.Metadata)
		if e != nil {
			return "", 0, 0, e
		}
		// Attaching new tracks must not revoke existing playback tickets.
		if _, e = write.ExecContext(ctx, "UPDATE cinema_objects SET metadata=$2,version=version+1,changed=now() WHERE id=$1", id, payload); e != nil {
			return "", 0, 0, e
		}
		if e = write.Commit(); e != nil {
			return "", 0, 0, e
		}
		x.Version++
	}
	if len(missingCaptions(opt, append(known, found...))) > 0 {
		if !opt.Retry {
			return "unavailable", x.Version, 0, nil
		}
		return "waiting", x.Version, -1, nil
	}
	return "ready", x.Version, 43200, nil
}
func (s *server) cinemaCaptionWorker(ctx context.Context) {
	if env("LIFEOS_CINEMA_CAPTIONS", "on") == "off" {
		return
	}
	tick := time.NewTicker(12 * time.Second)
	defer tick.Stop()
	scan := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if time.Now().After(scan) {
			_, e := s.db.ExecContext(ctx, `INSERT INTO cinema_caption_jobs(item,revision)
       SELECT o.id,o.version FROM cinema_objects o LEFT JOIN cinema_caption_jobs j ON j.item=o.id
       WHERE o.purpose='video' AND o.state='ready' AND NOT o.concealed AND (j.item IS NULL OR (j.revision<>o.version AND j.state NOT IN ('working','queued')))
       ON CONFLICT(item) DO UPDATE SET due=now(),revision=excluded.revision,state='queued',attempts=0 WHERE cinema_caption_jobs.state NOT IN ('working','queued')`)
			if e != nil {
				continue
			}
			scan = time.Now().Add(45 * time.Second)
		}
		var id, owner string
		var tries, version int
		e := s.db.QueryRowContext(ctx, `WITH task AS (SELECT j.item,o.owner,o.version FROM cinema_caption_jobs j JOIN cinema_objects o ON j.item=o.id WHERE NOT o.concealed AND o.state='ready' AND o.purpose='video' AND j.due<=now() ORDER BY j.due,o.created DESC FOR UPDATE OF j SKIP LOCKED LIMIT 1)
    UPDATE cinema_caption_jobs j SET state='working',due=now()+interval '12 minutes' FROM task WHERE j.item=task.item RETURNING j.item,task.owner,j.attempts,task.version`).Scan(&id, &owner, &tries, &version)
		if e != nil {
			continue
		}
		job, cancel := context.WithTimeout(ctx, 9*time.Minute)
		state, rev, minutes, err := s.captionJob(job, owner, id)
		cancel()
		if err != nil {
			state = "waiting"
			minutes = -1
		}
		if rev == 0 {
			rev = version
		}
		if minutes < 0 {
			minutes = min(10080, 30<<min(tries, 9))
		} else {
			tries = 0
		}
		_, _ = s.db.ExecContext(ctx, `UPDATE cinema_caption_jobs SET state=$2,attempts=$3,checked=now(),revision=$4,due=CASE WHEN $5::int=0 THEN 'infinity'::timestamptz ELSE now()+($5::int)*interval '1 minute' END WHERE item=$1 AND state='working'`, id, state, tries+1, rev, minutes)
	}
}

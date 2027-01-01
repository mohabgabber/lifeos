package model

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"lifeos/backend/internal/platform"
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

type CinemaCueSource struct {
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

var LanguageNames = map[string]string{"eng": "English", "ara": "Arabic", "fra": "French", "deu": "German", "spa": "Spanish", "ita": "Italian", "jpn": "Japanese", "kor": "Korean", "tur": "Turkish", "por": "Portuguese", "rus": "Russian", "hin": "Hindi", "zho": "Chinese", "nld": "Dutch"}

func captionLanguage(label string) string {
	text := " " + strings.ToLower(regexp.MustCompile(`[^\pL]+`).ReplaceAllString(label, " ")) + " "
	for k, v := range LanguageNames {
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
func NormalizeCaptions(body []byte, duration float64) ([]byte, error) {
	if len(body) > 2<<20 || !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		return nil, CatalogDown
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
			return nil, CatalogDown
		}
		text := []string{}
		for i++; i < len(lines) && strings.TrimSpace(lines[i]) != ""; i++ {
			line := strings.TrimSpace(cueMarkup.ReplaceAllString(lines[i], ""))
			if len(line) > 1800 || len(text) > 12 || strings.Contains(line, "-->") {
				return nil, CatalogDown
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
			return nil, CatalogDown
		}
	}
	if count == 0 {
		return nil, CatalogDown
	}
	return []byte(out.String()), nil
}

func CandidateScore(c CinemaCueSource, x CinemaTitle, q CinemaQuery, slot CinemaSlot, opt CinemaOptions) int {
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

func cinemaChunkBytes(s *platform.Server, ctx context.Context, x CinemaTitle, n int64) ([]byte, error) {
	var sealed []byte
	e := s.Db.QueryRowContext(ctx, "SELECT data FROM cinema_chunks WHERE object_id=$1 AND part=$2", x.ID, n).Scan(&sealed)
	if e != nil {
		return nil, e
	}
	return CinemaPart(x.Owner, false, x.ID, n, sealed, false)
}

func MediaFingerprint(s *platform.Server, ctx context.Context, x CinemaTitle) string {
	if x.Size < 131072 {
		return ""
	}
	sum := uint64(x.Size)
	for _, off := range []int64{0, x.Size - 65536} {
		raw, e := cinemaChunkBytes(s, ctx, x, off/CinemaChunk)
		if e != nil {
			return ""
		}
		if off%CinemaChunk >= int64(len(raw)) {
			return ""
		}
		raw = raw[off%CinemaChunk:]
		if len(raw) < 65536 {
			b, e := cinemaChunkBytes(s, ctx, x, off/CinemaChunk+1)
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

type CaptionData struct {
	Language, Source string
	Body             []byte
}

// Only the single background worker calls the provider.
var CaptionCooldown time.Time

func RemoteCaptions(ctx context.Context, read platform.CatalogReader, imdb, hash string, q CinemaQuery, x CinemaTitle, slot CinemaSlot, opt CinemaOptions, want []string, duration float64) []CaptionData {
	if !CatalogID.MatchString(imdb) || len(want) == 0 || time.Now().Before(CaptionCooldown) {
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
	var res struct{ Subtitles []CinemaCueSource }
	body, e := read(ctx, addr+suffix+".json", 4<<20)
	if e != nil || json.Unmarshal(body, &res) != nil || len(res.Subtitles) == 0 {
		if suffix == "" || time.Now().Before(CaptionCooldown) {
			return nil
		}
		body, e = read(ctx, addr+".json", 4<<20)
		if e != nil || json.Unmarshal(body, &res) != nil {
			return nil
		}
	}
	scores := map[string]int{}
	candidates := []CinemaCueSource{}
	for _, c := range res.Subtitles {
		if !slices.Contains(want, c.Lang) {
			continue
		}
		score := CandidateScore(c, x, q, slot, opt)
		if score < 0 {
			continue
		}
		scores[c.URL] = score
		candidates = append(candidates, c)
	}
	sort.SliceStable(candidates, func(i, j int) bool { return scores[candidates[i].URL] > scores[candidates[j].URL] })
	found := []CaptionData{}
	for _, lang := range want {
		tries := 0
		for _, c := range candidates {
			if c.Lang != lang || tries >= 3 || ctx.Err() != nil || time.Now().Before(CaptionCooldown) {
				continue
			}
			tries++
			content, e := read(ctx, c.URL, 2<<20)
			if e != nil {
				continue
			}
			data, e := NormalizeCaptions(content, duration)
			if e != nil {
				continue
			}
			label := "OpenSubtitles"
			if hiLabel.MatchString(c.SubtitleFileName) {
				label += " · CC"
			}
			found = append(found, CaptionData{lang, label, data})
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
	s      *platform.Server
	x      CinemaTitle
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
		n := off / CinemaChunk
		if n != f.part || f.buf == nil {
			var b []byte
			var e error
			if f.hidden {
				var sealed []byte
				e = f.s.Db.QueryRowContext(f.ctx, "SELECT c.data FROM cinema_chunks c JOIN cinema_objects o ON o.id=c.object_id WHERE c.object_id=$1 AND c.part=$2 AND o.owner=$3 AND o.concealed AND o.state='ready' AND o.purpose='video'", f.x.ID, n, f.x.Owner).Scan(&sealed)
				if e == nil {
					b, e = CinemaPart(f.x.Owner, true, f.x.ID, n, sealed, false)
				}
			} else {
				b, e = cinemaChunkBytes(f.s, f.ctx, f.x, n)
			}
			if e != nil {
				return total, e
			}
			f.buf = b
			f.part = n
		}
		at := off % CinemaChunk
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
		return nil, CatalogDown
	}
	return body, e
}

func EmbeddedCaptions(s *platform.Server, ctx context.Context, x CinemaTitle, want []string, opt CinemaOptions) ([]CaptionData, float64) {
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return nil, 0
	}
	path := "/" + platform.RandomID()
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
	out := []CaptionData{}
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
		cues, err := NormalizeCaptions(raw, duration)
		if err == nil {
			out = append(out, CaptionData{lang, "Embedded", cues})
		}
	}
	return out, duration
}

func MissingCaptions(opt CinemaOptions, captions []CaptionData) []string {
	want := []string{}
	for _, lang := range []string{opt.Primary, opt.Secondary} {
		if lang != "" && !slices.ContainsFunc(captions, func(c CaptionData) bool { return c.Language == lang }) {
			want = append(want, lang)
		}
	}
	return want
}

func KnownCaptions(ctx context.Context, tx *sql.Tx, x CinemaTitle) ([]CaptionData, error) {
	var out []CaptionData
	for _, id := range x.Metadata.Captions {
		var buf []byte
		if e := tx.QueryRowContext(ctx, "SELECT metadata FROM cinema_objects WHERE id=$1 AND owner=$2 AND purpose='captions' AND NOT concealed AND state='ready'", id, x.Owner).Scan(&buf); e != nil {
			return nil, e
		}
		data, e := CinemaCrypt(x.Owner, false, "metadata/"+id, buf, false)
		if e != nil {
			return nil, e
		}
		var m CinemaMeta
		if e = json.Unmarshal(data, &m); e != nil {
			return nil, e
		}
		lang := m.Language
		if !ValidLang(lang) {
			lang = captionLanguage(m.Title)
		}
		out = append(out, CaptionData{lang, "", nil})
	}
	return out, nil
}

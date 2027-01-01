package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const cinemaAnalysisSchema = `
CREATE TABLE IF NOT EXISTS cinema_analysis(
 item text PRIMARY KEY REFERENCES cinema_objects(id) ON DELETE CASCADE,
 revision int NOT NULL,
 due timestamptz NOT NULL,
 series text NOT NULL DEFAULT '',
 result bytea
);
CREATE INDEX IF NOT EXISTS cinema_analysis_series ON cinema_analysis(series) WHERE series<>'';
`

type cinemaAlignment struct {
	Offset float64 `json:"offset"`
	Rate   float64 `json:"rate"`
}
type cinemaFindings struct {
	Issue       string                     `json:"issue,omitempty"`
	Suggestions map[string]cinemaAlignment `json:"suggestions,omitempty"`
	Skips       []cinemaChapter            `json:"skips,omitempty"`
}
type screenSample struct {
	Findings        cinemaFindings
	Duration        float64
	Opening, Ending []byte
	Frames          []byte
	Episode         int
}

func loadFindings(ctx context.Context, tx *sql.Tx, items []cinemaTitle) error {
	byID := map[string]*cinemaTitle{}
	ids := []string{}
	for i := range items {
		if items[i].Purpose == "video" {
			ids = append(ids, items[i].ID)
			byID[items[i].ID] = &items[i]
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, e := tx.QueryContext(ctx, `SELECT a.item,a.result FROM cinema_analysis a JOIN cinema_objects o ON o.id=a.item AND o.version=a.revision AND NOT o.concealed WHERE a.item=ANY($1) AND a.result IS NOT NULL`, ids)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var enc []byte
		if e = rows.Scan(&id, &enc); e != nil {
			return e
		}
		x := byID[id]
		if x == nil {
			continue
		}
		raw, err := cinemaCrypt(x.owner, false, "analysis/"+id, enc, false)
		var sample screenSample
		if err == nil && json.Unmarshal(raw, &sample) == nil {
			x.Findings = &sample.Findings
		}
	}
	return rows.Err()
}

// Align voice-band energy to caption activity in independent windows. Ambiguous,
// flat and sparsely captioned samples deliberately yield no recommendation.
func captionShift(energy []byte, at float64, cues [][2]int) (float64, bool) {
	if len(energy) < 600 {
		return 0, false
	}
	on := make([]bool, len(energy))
	for _, c := range cues {
		a, b := max(0, c[0]-int(at*10)), min(len(on), c[1]-int(at*10))
		for j := a; j < b; j++ {
			on[j] = true
		}
	}
	best := 0.0
	index := 0
	var scores [241]float64
	for d := -120; d <= 120; d++ {
		var sx, sy, sxy, sxx float64
		for i := 120; i < len(on)-120; i++ {
			x := float64(energy[i+d])
			sx += x
			sxx += x * x
			if on[i] {
				sy++
				sxy += x
			}
		}
		n := float64(len(on) - 240)
		if sy < n*.15 || sy > n*.85 || sxx*n <= sx*sx {
			continue
		}
		score := (n*sxy - sx*sy) / math.Sqrt((sxx*n-sx*sx)*(n*sy-sy*sy))
		scores[120+d] = score
		if score > best {
			best, index = score, d
		}
	}
	if best < .29 {
		return 0, false
	}
	for i, v := range scores {
		if math.Abs(float64(i-120-index)) > 12 && v > best-.06 {
			return 0, false
		}
	}
	return float64(index) / 10, true
}
func voiceEnergy(raw []byte) []byte {
	e := make([]byte, len(raw)/200)
	for i := range e {
		sum := 0.0
		for _, x := range raw[i*200 : (i+1)*200] {
			sum += math.Abs(float64(x) - 128)
		}
		e[i] = byte(math.Round(math.Log1p(sum/200) * 48))
	}
	return e
}

// Contrast-normalized one-second windows. Require at least 22 consecutive
// seconds and reject silence or a static slate.
func repeatedSegment(a, b []byte, stride int) (int, int) {
	start, best := 0, 0
	for d := -len(a)/stride + 22; d <= len(b)/stride-22; d++ {
		run := 0
		for i := max(0, -d); i < min(len(a)/stride, len(b)/stride-d); i++ {
			var x, y, xx, yy, xy float64
			for k := 0; k < stride; k++ {
				u, v := float64(a[i*stride+k]), float64(b[(i+d)*stride+k])
				x += u
				y += v
				xx += u * u
				yy += v * v
				xy += u * v
			}
			n := float64(stride)
			if n*xx-x*x > n*n*9 && n*yy-y*y > n*n*9 && n*xy-x*y > .76*math.Sqrt((n*xx-x*x)*(n*yy-y*y)) {
				run++
			} else {
				run = 0
			}
			if run > best {
				start, best = i-run+1, run
			}
		}
	}
	if best < 22 {
		return 0, 0
	}
	return start, start + best
}

func (s *server) sampleScreen(ctx context.Context, x cinemaTitle, episode int) (sample screenSample) {
	sample.Episode = episode
	sample.Findings.Issue = "Media probe unavailable"
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return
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
	format := "matroska"
	if x.Mime == "video/mp4" {
		format = "mov"
	}
	input := "http://" + listener.Addr().String() + path
	base := []string{"-v", "error", "-protocol_whitelist", "http,tcp", "-f", format, "-threads", "1"}
	data, e := movieProbe(ctx, "ffprobe", append(base, "-i", input, "-select_streams", "v:0", "-show_entries", "format=duration:stream=codec_name", "-of", "json")...)
	var info struct {
		Format  struct{ Duration string }
		Streams []struct {
			Codec string `json:"codec_name"`
		}
	}
	if e != nil || json.Unmarshal(data, &info) != nil || len(info.Streams) == 0 {
		return
	}
	sample.Findings.Issue = ""
	if info.Streams[0].Codec != "h264" && info.Streams[0].Codec != "vp9" && info.Streams[0].Codec != "av1" {
		sample.Findings.Issue = "May require compatible playback"
	}
	dur, _ := strconv.ParseFloat(info.Format.Duration, 64)
	if dur < 180 || dur > 864000 || math.IsNaN(dur) || ctx.Err() != nil {
		return
	}
	sample.Duration = dur
	if episode <= 0 && len(x.Metadata.Captions) == 0 {
		return
	}
	width := math.Min(240, math.Floor(dur/3))
	last := dur - width
	audio := func(t float64) []byte {
		pcm, _ := movieProbe(ctx, "ffmpeg", append(base, "-ss", strconv.Itoa(int(t)), "-i", input, "-t", strconv.Itoa(int(width)), "-map", "0:a:0", "-vn", "-ac", "1", "-af", "highpass=f=180,lowpass=f=950", "-ar", "2000", "-f", "u8", "pipe:1")...)
		return voiceEnergy(pcm)
	}
	sample.Opening = audio(0)
	sample.Ending = audio(last)
	if episode > 0 {
		sample.Frames, _ = movieProbe(ctx, "ffmpeg", append(base, "-ss", "0", "-i", input, "-t", strconv.Itoa(int(width)), "-map", "0:v:0", "-an", "-vf", "fps=1,scale=4:4,format=gray", "-threads", "1", "-f", "rawvideo", "pipe:1")...)
	}
	for _, id := range x.Metadata.Captions {
		if ctx.Err() != nil {
			return
		}
		raw, err := s.cinemaChunkBytes(ctx, cinemaTitle{ID: id, owner: x.owner}, 0)
		if err != nil {
			continue
		}
		cues := [][2]int{}
		for _, line := range strings.Split(string(raw), "\n") {
			if m := cueLine.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
				cues = append(cues, [2]int{captionTime(m[1:5]) / 100, captionTime(m[5:]) / 100})
			}
		}
		first, ok := captionShift(sample.Opening, 0, cues)
		if !ok {
			continue
		}
		end, ok := captionShift(sample.Ending, math.Floor(last), cues)
		if !ok {
			continue
		}
		drift := (end - first) / last
		if math.Abs(drift) > .012 {
			continue
		}
		offset := first - drift*width*.5
		if math.Abs(offset) < .35 && math.Abs(end) < .35 {
			continue
		}
		if sample.Findings.Suggestions == nil {
			sample.Findings.Suggestions = map[string]cinemaAlignment{}
		}
		sample.Findings.Suggestions[id] = cinemaAlignment{Offset: offset, Rate: drift}
	}
	return
}

func matchSegments(x *screenSample, other screenSample) {
	if x.Episode == other.Episode || x.Duration <= 0 || other.Duration <= 0 {
		return
	}
	start, end := repeatedSegment(x.Opening, other.Opening, 10)
	vs, ve := repeatedSegment(x.Frames, other.Frames, 16)
	if ve > vs && end > start && min(ve, end)-max(vs, start) >= 16 {
		x.Findings.Skips = []cinemaChapter{{"Opening", float64(max(vs, start))}, {"Episode", float64(min(ve, end))}}
	}
	a, b := repeatedSegment(x.Ending, other.Ending, 10)
	if b > a && b >= len(x.Ending)/10-6 {
		from := x.Duration - float64(len(x.Ending))/10 + float64(a)
		x.Findings.Skips = append(x.Findings.Skips, cinemaChapter{"Credits", from}, cinemaChapter{"End", x.Duration})
	}
}
func (s *server) analyzeScreen(ctx context.Context, owner, id string, version int) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	member, err := backgroundMediaAccess(ctx, tx, owner, "cinema")
	if err != nil {
		return
	}
	actor := youtubeActor(member)
	x, err := cinemaOne(ctx, tx, actor, id, false)
	if err != nil || !x.Owned || x.Version != version || x.State != "ready" {
		return
	}
	q, slot, _, err := screenLookup(ctx, tx, actor, x)
	if err != nil {
		return
	}
	_ = tx.Rollback()
	series := ""
	if slot.Episode > 0 && q.Name != "" {
		series = digest(owner + "/" + q.Name + "/" + strconv.Itoa(slot.Season))
	}
	sample := s.sampleScreen(ctx, x, slot.Episode)
	if ctx.Err() != nil {
		return
	}
	persist := func(key string, revision int, result screenSample) {
		raw, e := json.Marshal(result)
		if e != nil {
			return
		}
		sealed, e := cinemaCrypt(owner, false, "analysis/"+key, raw, true)
		if e != nil {
			return
		}
		_, _ = s.db.ExecContext(ctx, `UPDATE cinema_analysis SET result=$1,series=$2,due=now()+interval '30 days' WHERE item=$3 AND revision=$4`, sealed, series, key, revision)
	}
	if series != "" {
		var key string
		var data []byte
		var revision int
		err = s.db.QueryRowContext(ctx, `SELECT item,result,revision FROM cinema_analysis JOIN cinema_objects o ON item=o.id WHERE o.owner=$1 AND NOT o.concealed AND series=$2 AND item<>$3 AND result IS NOT NULL ORDER BY due DESC LIMIT 1`, owner, series, id).Scan(&key, &data, &revision)
		if err == nil {
			raw, e := cinemaCrypt(owner, false, "analysis/"+key, data, false)
			var other screenSample
			if e == nil && json.Unmarshal(raw, &other) == nil {
				matchSegments(&sample, other)
				if len(other.Findings.Skips) == 0 {
					matchSegments(&other, sample)
					persist(key, revision, other)
				}
			}
		}
	}
	persist(id, version, sample)
}
func (s *server) cinemaAnalysisWorker(ctx context.Context) {
	if env("LIFEOS_CINEMA_ANALYSIS", "on") == "off" {
		return
	}
	tick := time.NewTicker(40 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		var id, owner string
		var version int
		e := s.db.QueryRowContext(ctx, `WITH candidate AS (
 SELECT o.id,o.owner,o.version FROM cinema_objects o LEFT JOIN cinema_analysis a ON a.item=o.id
 WHERE NOT o.concealed AND o.purpose='video' AND o.state='ready' AND (a.item IS NULL OR a.due<=now() OR a.revision<>o.version)
 ORDER BY o.created DESC LIMIT 1 FOR UPDATE OF o SKIP LOCKED
 ), claim AS (INSERT INTO cinema_analysis(item,revision,due) SELECT id,version,now()+interval '1 day' FROM candidate
 ON CONFLICT(item) DO UPDATE SET revision=excluded.revision,due=excluded.due RETURNING item)
 SELECT id,owner,version FROM candidate JOIN claim ON item=id`).Scan(&id, &owner, &version)
		if e != nil {
			continue
		}
		job, cancel := context.WithTimeout(ctx, 3*time.Minute)
		s.analyzeScreen(job, owner, id, version)
		cancel()
	}
}

// Thumbnails are optional. Never compete for an unbounded number of decoders
// or persist frame data outside the playback session.
var previewSlots = make(chan struct{}, 2)

func (s *server) previewFrame(ctx context.Context, x cinemaTitle, at int) (any, error) {
	select {
	case previewSlots <- struct{}{}:
		defer func() { <-previewSlots }()
	default:
		return fields{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
	defer cancel()
	input, closeSource, err := movieRangeSource(ctx, x.Mime, func(c context.Context) io.ReadSeeker {
		return io.NewSectionReader(&scanReader{ctx: c, s: s, x: x}, 0, x.Size)
	})
	if err != nil {
		return fields{}, nil
	}
	defer closeSource()
	args := append([]string{"-nostdin", "-threads", "1", "-filter_threads", "1", "-ss", strconv.Itoa(at)}, input...)
	frame, e := movieProbe(ctx, "ffmpeg", append(args, "-map", "0:V:0", "-frames:v", "1", "-an", "-sn", "-dn", "-vf", "scale=192:108:force_original_aspect_ratio=decrease", "-c:v", "mjpeg", "-threads", "1", "-q:v", "7", "-f", "image2pipe", "pipe:1")...)
	if e != nil || len(frame) > 64000 || len(frame) == 0 {
		return fields{}, nil
	}
	return fields{"frame": frame}, nil
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

var liveEncoders = make(chan struct{}, 2)

const liveSeconds = 6
const maxLiveSegments = 14400

// Content IDs are immutable. Cache only technical metadata after rechecking
// the request's stream grant. No media, titles or session identifiers are stored.
type cinemaProbe struct {
	codec   string
	seconds float64
}
type cinemaProbeCache struct {
	mu      sync.Mutex
	entries map[string]cinemaProbe
}

func (c *cinemaProbeCache) get(id string) (cinemaProbe, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.entries[id]
	return p, ok
}
func (c *cinemaProbeCache) put(id string, p cinemaProbe) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]cinemaProbe)
	}
	if len(c.entries) >= 256 {
		for k := range c.entries {
			delete(c.entries, k)
			break
		}
	}
	c.entries[id] = p
}
func probeLive(ctx context.Context, input []string) (cinemaProbe, error) {
	raw, e := movieProbe(ctx, "ffprobe", append(input, "-select_streams", "v:0", "-show_entries", "stream=codec_name:format=duration", "-of", "json")...)
	if e != nil {
		return cinemaProbe{}, e
	}
	var info struct {
		Streams []struct {
			Codec string `json:"codec_name"`
		}
		Format struct{ Duration string }
	}
	if json.Unmarshal(raw, &info) != nil || len(info.Streams) == 0 {
		return cinemaProbe{}, missing
	}
	seconds, _ := strconv.ParseFloat(info.Format.Duration, 64)
	return cinemaProbe{info.Streams[0].Codec, seconds}, nil
}

// Split just the starting segment in half. Later segments retain their
// six-second duration to amortize seek and decoder startup costs.
func liveManifest(seconds float64, first int) string {
	if seconds <= 0 || math.IsNaN(seconds) || seconds > liveSeconds*maxLiveSegments {
		return ""
	}
	var out strings.Builder
	out.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-TARGETDURATION:6\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	for n := 0; float64(n*liveSeconds) < seconds; n++ {
		length := min(float64(liveSeconds), seconds-float64(n*liveSeconds))
		if n == first && length > liveSeconds/2+0.5 {
			fmt.Fprintf(&out, "#EXTINF:%.6f,\ncompatible.%da.ts\n#EXTINF:%.6f,\ncompatible.%db.ts\n", float64(liveSeconds/2), n, length-liveSeconds/2, n)
		} else {
			fmt.Fprintf(&out, "#EXTINF:%.6f,\ncompatible.%d.ts\n", length, n)
		}
	}
	out.WriteString("#EXT-X-ENDLIST\n")
	return out.String()
}

// Each local range request reads through the same session and per-chunk
// authorisation as the original player. No transcoded media survives the request.
func liveSource(ctx context.Context, f cinemaReader) ([]string, func(), error) {
	return movieRangeSource(ctx, f.mime, func(ctx context.Context) io.ReadSeeker {
		reader := f
		reader.ctx = ctx
		return &reader
	})
}
func movieRangeSource(ctx context.Context, mime string, open func(context.Context) io.ReadSeeker) ([]string, func(), error) {
	format := "mov"
	switch mime {
	case "video/x-matroska", "video/webm":
		format = "matroska"
	case "video/mp4", "video/quicktime":
	default:
		return nil, nil, missing
	}
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return nil, nil, e
	}
	path := "/" + randomID()
	srv := http.Server{ReadHeaderTimeout: 4 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != path || ctx.Err() != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime)
		http.ServeContent(w, r, "video", time.Time{}, open(r.Context()))
	})}
	go func() { _ = srv.Serve(listener) }()
	return []string{"-v", "error", "-protocol_whitelist", "http,tcp", "-probesize", "2097152", "-analyzeduration", "3000000", "-f", format, "-i", "http://" + listener.Addr().String() + path}, func() { _ = srv.Close() }, nil
}

func livePart(ctx context.Context, input []string, n int, half string) ([]byte, error) {
	if n < 0 || n >= maxLiveSegments {
		return nil, missing
	}
	at, seconds := n*liveSeconds, liveSeconds
	if half != "" {
		seconds /= 2
		if half == "b" {
			at += seconds
		}
	}
	start := strconv.Itoa(at)
	args := append([]string{"-nostdin", "-threads", "2", "-filter_threads", "1", "-ss", start}, input...)
	args = append(args, "-t", strconv.Itoa(seconds), "-map", "0:v:0", "-map", "0:a:0?", "-sn", "-dn", "-map_metadata", "-1", "-map_chapters", "-1", "-vf", "scale=-2:trunc(min(ih\\,720)/2)*2,setsar=1", "-c:v", "libx264", "-threads", "2", "-preset", "ultrafast", "-tune", "zerolatency", "-pix_fmt", "yuv420p", "-crf", "22", "-maxrate", "3500k", "-bufsize", "5000k", "-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", "128k", "-output_ts_offset", start, "-f", "mpegts", "-muxdelay", "0", "pipe:1")
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Env = []string{"LANG=C", "AV_LOG_FORCE_NOCOLOR=1"}
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		return nil, e
	}
	const limit = 8 << 20
	data, e := io.ReadAll(io.LimitReader(stdout, limit+1))
	_ = stdout.Close()
	if cmd.Wait() != nil || e != nil || len(data) > limit || len(data) < 188 || len(data)%188 != 0 || data[0] != 0x47 {
		return nil, problem{422, "Unable to prepare compatible playback"}
	}
	return data, nil
}

func (s *server) liveCinema(w http.ResponseWriter, r *http.Request, file, token, session string) (any, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	f := cinemaReader{ctx: ctx, db: s.db, token: token, session: session, part: -1}
	if err := s.db.QueryRowContext(ctx, "SELECT f.owner,f.id,f.media_type,f.bytes,f.concealed"+cinemaStreamSQL+" AND f.id=o.id", token, session).Scan(&f.owner, &f.id, &f.mime, &f.size, &f.hidden); err != nil {
		return nil, err
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	n, half := -1, ""
	var probe cinemaProbe
	var cached bool
	if file == "compatible.m3u8" || file == "compatible.json" {
		probe, cached = s.cinemaProbes.get(f.id)
	} else {
		num := strings.TrimSuffix(strings.TrimPrefix(file, "compatible."), ".ts")
		if strings.HasSuffix(num, "a") || strings.HasSuffix(num, "b") {
			half = num[len(num)-1:]
			num = num[:len(num)-1]
		}
		var e error
		n, e = strconv.Atoi(num)
		if e != nil || n < 0 || n >= maxLiveSegments || file != fmt.Sprintf("compatible.%d%s.ts", n, half) {
			return nil, missing
		}
	}
	var input []string
	if !cached {
		select {
		case liveEncoders <- struct{}{}:
			defer func() { <-liveEncoders }()
		case <-ctx.Done():
			return nil, problem{503, "Playback busy"}
		}
		var closeSource func()
		var e error
		input, closeSource, e = liveSource(ctx, f)
		if e != nil {
			return nil, e
		}
		defer closeSource()
		if n < 0 {
			probe, e = probeLive(ctx, input)
			if e != nil {
				return nil, e
			}
			if probe.seconds > 0 {
				s.cinemaProbes.put(f.id, probe)
			}
		}
	}
	if file == "compatible.json" {
		codec := probe.codec
		return fields{"compatible": codec == "hevc" || codec == "mpeg4" || codec == "mpeg2video"}, nil
	}
	if n < 0 {
		start, _ := strconv.Atoi(r.URL.Query().Get("start"))
		body := liveManifest(probe.seconds, start/liveSeconds)
		if body == "" {
			return nil, missing
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = io.WriteString(w, body)
		return nil, nil
	}
	data, e := livePart(ctx, input, n, half)
	if e != nil {
		return nil, e
	}
	var allowed int
	if err := s.db.QueryRowContext(ctx, "SELECT 1"+cinemaStreamSQL+" AND f.id=o.id", token, session).Scan(&allowed); err != nil {
		return nil, err
	}
	w.Header().Set("Content-Type", "video/mp2t")
	http.ServeContent(w, r, "clip.ts", time.Time{}, bytes.NewReader(data))
	return nil, nil
}

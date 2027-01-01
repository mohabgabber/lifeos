package model

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"lifeos/backend/internal/platform"
	"math"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

var liveEncoders = make(chan struct{}, 2)

const liveSeconds = 6

const maxLiveSegments = 14400

func probeLive(ctx context.Context, input []string) (platform.CinemaProbe, error) {
	raw, e := movieProbe(ctx, "ffprobe", append(input, "-select_streams", "v:0", "-show_entries", "stream=codec_name:format=duration", "-of", "json")...)
	if e != nil {
		return platform.CinemaProbe{}, e
	}
	var info struct {
		Streams []struct {
			Codec string `json:"codec_name"`
		}
		Format struct{ Duration string }
	}
	if json.Unmarshal(raw, &info) != nil || len(info.Streams) == 0 {
		return platform.CinemaProbe{}, platform.Missing
	}
	seconds, _ := strconv.ParseFloat(info.Format.Duration, 64)
	return platform.CinemaProbe{Codec: info.Streams[0].Codec, Seconds: seconds}, nil
}

// Split just the starting segment in half. Later segments retain their
// six-second duration to amortize seek and decoder startup costs.
func LiveManifest(seconds float64, first int) string {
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
func liveSource(ctx context.Context, f CinemaReader) ([]string, func(), error) {
	return movieRangeSource(ctx, f.mime, func(ctx context.Context) io.ReadSeeker {
		reader := f
		reader.Ctx = ctx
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
		return nil, nil, platform.Missing
	}
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return nil, nil, e
	}
	path := "/" + platform.RandomID()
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
		return nil, platform.Missing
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
		return nil, platform.Problem{Code: 422, Text: "Unable to prepare compatible playback"}
	}
	return data, nil
}

func liveCinema(s *platform.Server, w http.ResponseWriter, r *http.Request, file, token, session string) (any, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	f := CinemaReader{Ctx: ctx, Db: s.Db, Token: token, Session: session, Part: -1}
	if err := s.Db.QueryRowContext(ctx, "SELECT f.owner,f.id,f.media_type,f.bytes,f.concealed"+cinemaStreamSQL+" AND f.id=o.id", token, session).Scan(&f.owner, &f.id, &f.mime, &f.size, &f.hidden); err != nil {
		return nil, err
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	n, half := -1, ""
	var probe platform.CinemaProbe
	var cached bool
	if file == "compatible.m3u8" || file == "compatible.json" {
		probe, cached = s.CinemaProbes.Get(f.id)
	} else {
		num := strings.TrimSuffix(strings.TrimPrefix(file, "compatible."), ".ts")
		if strings.HasSuffix(num, "a") || strings.HasSuffix(num, "b") {
			half = num[len(num)-1:]
			num = num[:len(num)-1]
		}
		var e error
		n, e = strconv.Atoi(num)
		if e != nil || n < 0 || n >= maxLiveSegments || file != fmt.Sprintf("compatible.%d%s.ts", n, half) {
			return nil, platform.Missing
		}
	}
	var input []string
	if !cached {
		select {
		case liveEncoders <- struct{}{}:
			defer func() { <-liveEncoders }()
		case <-ctx.Done():
			return nil, platform.Problem{Code: 503, Text: "Playback busy"}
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
			if probe.Seconds > 0 {
				s.CinemaProbes.Put(f.id, probe)
			}
		}
	}
	if file == "compatible.json" {
		codec := probe.Codec
		return platform.Fields{"compatible": codec == "hevc" || codec == "mpeg4" || codec == "mpeg2video"}, nil
	}
	if n < 0 {
		start, _ := strconv.Atoi(r.URL.Query().Get("start"))
		body := LiveManifest(probe.Seconds, start/liveSeconds)
		if body == "" {
			return nil, platform.Missing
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
	if err := s.Db.QueryRowContext(ctx, "SELECT 1"+cinemaStreamSQL+" AND f.id=o.id", token, session).Scan(&allowed); err != nil {
		return nil, err
	}
	w.Header().Set("Content-Type", "video/mp2t")
	http.ServeContent(w, r, "clip.ts", time.Time{}, bytes.NewReader(data))
	return nil, nil
}

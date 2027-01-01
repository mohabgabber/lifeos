// The transcoder receives one authorized file per request. It has no database
// connection, sessions, media roots, container socket or external network.
package main

import (
	"context"
	"crypto/subtle"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const bound = 1536 << 20

func render(ctx context.Context, folder, profile string) error {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-protocol_whitelist", "file", "-format_whitelist", "mov,matroska,webm,avi,ogg,mov,mp4,m4a,3gp,3g2,mj2", "-threads", "2", "-i", "input", "-map", "0:v:0", "-map", "0:a:0?", "-map_metadata", "-1", "-map_chapters", "-1", "-sn", "-dn"}
	if profile == "copy" {
		args = append(args, "-c", "copy")
	} else {
		height, rate, buffer := "360", "850k", "1700k"
		switch profile {
		case "1080p":
			height, rate, buffer = "1080", "4800k", "9600k"
		case "480p":
			height, rate, buffer = "480", "1350k", "2700k"
		case "720p":
			height, rate, buffer = "720", "2600k", "5200k"
		}
		args = append(args, "-vf", "scale=-2:'trunc(min(ih,"+height+")/2)*2':force_divisible_by=2,setsar=1", "-pix_fmt", "yuv420p", "-c:v", "libx264", "-preset", "veryfast", "-threads", "2", "-crf", "22", "-sc_threshold", "0", "-force_key_frames", "expr:gte(t,n_forced*6)", "-maxrate", rate, "-bufsize", buffer, "-c:a", "aac", "-ac", "2", "-b:a", "128k")
	}
	args = append(args, "-f", "hls", "-hls_time", "6", "-hls_list_size", "0", "-hls_playlist_type", "vod", "-hls_segment_filename", "%06d.ts", "index.m3u8")
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Dir = folder
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + folder}
	return cmd.Run()
}

func serve(w http.ResponseWriter, r *http.Request) {
	key := os.Getenv("CINEMA_WORKER_KEY")
	profile := r.PathValue("profile")
	audio := strings.HasPrefix(r.URL.Path, "/audio/")
	permitted := slices.Contains([]string{"copy", "360p", "480p", "720p", "1080p"}, profile)
	if audio {
		key = os.Getenv("MUSIC_WORKER_KEY")
		permitted = slices.Contains([]string{"64", "128", "256", "320"}, profile)
	}
	if len(key) < 32 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+key)) != 1 || !permitted {
		http.NotFound(w, r)
		return
	}
	select {
	case slots <- true:
		defer func() { <-slots }()
	default:
		http.Error(w, "Busy", 429)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Minute)
	defer cancel()
	folder, err := os.MkdirTemp("", "job-")
	if err != nil {
		http.Error(w, "No temporary space", 503)
		return
	}
	defer os.RemoveAll(folder)
	f, err := os.CreateTemp(folder, "partial")
	if err != nil {
		http.Error(w, "No temporary space", 503)
		return
	}
	n, e := io.Copy(f, http.MaxBytesReader(w, r.Body, bound))
	err = f.Close()
	if e != nil || err != nil || n < 20 || n != r.ContentLength || os.Rename(f.Name(), filepath.Join(folder, "input")) != nil {
		http.Error(w, "Incomplete source", 400)
		return
	}
	if audio {
		transcodeAudio(ctx, w, folder, profile)
		return
	}
	if err = render(ctx, folder, profile); err != nil {
		http.Error(w, "Unsupported source or capacity exceeded", 422)
		return
	}
	manifest, err := os.ReadFile(filepath.Join(folder, "index.m3u8"))
	if err != nil || len(manifest) > 2<<20 || !strings.Contains(string(manifest), "#EXT-X-ENDLIST") {
		http.Error(w, "Incomplete output", 422)
		return
	}
	durations := []float64{}
	for _, line := range strings.Split(string(manifest), "\n") {
		if raw, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
			seconds, e := strconv.ParseFloat(strings.TrimRight(raw, ",\r"), 64)
			if e != nil || seconds <= 0 || seconds > 60 || math.IsNaN(seconds) {
				http.Error(w, "Invalid duration", 422)
				return
			}
			durations = append(durations, seconds)
		}
	}
	if len(durations) == 0 || len(durations) > 12000 {
		http.Error(w, "Output too long", 422)
		return
	}
	out := multipart.NewWriter(w)
	w.Header().Set("Content-Type", "multipart/mixed; boundary="+out.Boundary())
	w.Header().Set("X-Parts", strconv.Itoa(len(durations)))
	w.Header().Set("Cache-Control", "no-store")
	for i, d := range durations {
		part, err := out.CreatePart(textproto.MIMEHeader{"Content-Type": {"video/mp2t"}, "X-Duration": {fmt.Sprint(d)}})
		if err != nil {
			return
		}
		file, err := os.Open(filepath.Join(folder, fmt.Sprintf("%06d.ts", i)))
		if err != nil {
			return
		}
		n, err := io.Copy(part, io.LimitReader(file, (16<<20)+1))
		file.Close()
		if err != nil || n <= 0 || n > 16<<20 {
			return
		}
	}
	out.Close()
}

var slots = make(chan bool, 1)

func transcodeAudio(ctx context.Context, w http.ResponseWriter, folder, rate string) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-protocol_whitelist", "file", "-format_whitelist", "aac,mp3,wav,flac,ogg,mov,mp4,m4a,3gp,3g2,mj2", "-threads", "2", "-i", "input", "-map", "0:a:0", "-vn", "-sn", "-dn", "-map_metadata", "-1", "-map_chapters", "-1", "-ac", "2", "-c:a", "libmp3lame", "-b:a", rate+"k", "-threads", "2", "track.mp3")
	cmd.Dir = folder
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + folder}
	if cmd.Run() != nil {
		http.Error(w, "Cannot prepare audio", 422)
		return
	}
	file, e := os.Open(filepath.Join(folder, "track.mp3"))
	if e != nil {
		http.Error(w, "Output unavailable", 422)
		return
	}
	defer file.Close()
	stat, e := file.Stat()
	if e != nil || stat.Size() <= 32 || stat.Size() > 1<<30 {
		http.Error(w, "Invalid audio", 422)
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Content-Length", strconv.FormatInt(stat.Size(), 10))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, file)
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /encode/{profile}", serve)
	mux.HandleFunc("POST /audio/{profile}", serve)
	addr := os.Getenv("CINEMA_WORKER_ADDR")
	if addr == "" {
		addr = ":8090"
	}
	server := http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 10 * time.Minute, WriteTimeout: 30 * time.Minute, MaxHeaderBytes: 8192}
	if err := server.ListenAndServe(); err != nil {
		os.Exit(1)
	}
}

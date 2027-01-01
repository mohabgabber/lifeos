package model

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"lifeos/backend/internal/platform"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Generate only when someone opens the player. Cache a compact envelope
// instead of pulling the entire recording into every client a second time.
var waveformSlot = make(chan struct{}, 1)

// Stream decrypted parts into the decoder one at a time. Run waits for
// stdin to finish before the caller uses the transaction again.
type waveReader struct {
	a               platform.AppRequest
	file            platform.AppFile
	part, remaining int64
	buf             bytes.Reader
	err             error
}

func (r *waveReader) Read(p []byte) (int, error) {
	if r.buf.Len() == 0 {
		if r.remaining == 0 {
			return 0, io.EOF
		}
		raw, err := r.a.ReadFilePart(r.file, r.part)
		if err != nil {
			r.err = err
			return 0, err
		}
		r.buf.Reset(raw)
		r.remaining -= int64(len(raw))
		r.part++
	}
	return r.buf.Read(p)
}

// Sum squared samples, doubling the resolution interval as needed. A long
// podcast and a short song use the same bounded amount of working memory.
type WaveEnvelope struct {
	energy        [7680]float64
	samples, span int
	odd           bool
	low           byte
}

func (w *WaveEnvelope) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 {
		return 0, nil
	}
	if w.span == 0 {
		w.span = 1
	}
	if w.odd {
		w.sample(uint16(p[0])<<8 | uint16(w.low))
		p = p[1:]
		w.odd = false
	}
	for len(p) >= 2 {
		w.sample(binary.LittleEndian.Uint16(p))
		p = p[2:]
	}
	if len(p) > 0 {
		w.low = p[0]
		w.odd = true
	}
	return n, nil
}

func (w *WaveEnvelope) sample(v uint16) {
	if w.samples == len(w.energy)*w.span {
		mid := len(w.energy) / 2
		for i := 0; i < mid; i++ {
			w.energy[i] = w.energy[i*2] + w.energy[i*2+1]
		}
		clear(w.energy[mid:])
		w.span *= 2
	}
	f := float64(int16(v)) / 32768
	w.energy[w.samples/w.span] += f * f
	w.samples++
}

func (w *WaveEnvelope) Bins() []byte {
	if w.samples < 120 || w.odd {
		return nil
	}
	out := make([]byte, 120)
	n := (w.samples + w.span - 1) / w.span
	for i := range out {
		lo, hi := n*i/len(out), n*(i+1)/len(out)
		var sum float64
		for _, val := range w.energy[lo:hi] {
			sum += val
		}
		count := min(w.samples, hi*w.span) - lo*w.span
		out[i] = byte(min(255., math.Sqrt(math.Sqrt(sum/float64(count)))*380))
	}
	return out
}

// Analyze the original channels before decimation. Never use the display
// waveform to infer where to cut speech. Retain only integrals and bounded
// intervals, never the decoder log (which can contain private media tags).
type WaveProfile struct {
	Bins             []byte
	Integrated       *float64
	Peak             *float64
	Pauses           [][2]float64
	pending          []byte
	summary, opening bool
	start            float64
}

func (p *WaveProfile) Write(b []byte) (int, error) {
	size := len(b)
	for len(b) > 0 {
		end := bytes.IndexByte(b, '\n')
		if end < 0 {
			if len(p.pending)+len(b) <= 1024 {
				p.pending = append(p.pending, b...)
			}
			break
		}
		if end+len(p.pending) <= 1024 {
			line := strings.TrimSpace(string(append(p.pending, b[:end]...)))
			p.line(line)
		}
		p.pending = p.pending[:0]
		b = b[end+1:]
	}
	return size, nil
}

func (p *WaveProfile) line(line string) {
	if strings.HasPrefix(line, "[silencedetect @ ") && len(p.Pauses) < 2048 {
		_, tail, ok := strings.Cut(line, "] ")
		if !ok {
			return
		}
		f := strings.Fields(tail)
		if len(f) < 2 {
			return
		}
		t, e := strconv.ParseFloat(f[1], 64)
		if e != nil || !(t >= 0 && t < 864000) {
			return
		}
		switch f[0] {
		case "silence_start:":
			p.opening = true
			p.start = t
		case "silence_end:":
			if p.opening && t-p.start >= .8 && (len(p.Pauses) == 0 || p.Pauses[len(p.Pauses)-1][1] <= p.start) {
				p.Pauses = append(p.Pauses, [2]float64{p.start, t})
			}
			p.opening = false
		}
	}
	if strings.HasPrefix(line, "[Parsed_ebur128_") && strings.HasSuffix(line, "Summary:") {
		p.summary = true
		return
	}
	if !p.summary {
		return
	}
	f := strings.Fields(line)
	if len(f) != 3 {
		return
	}
	v, err := strconv.ParseFloat(f[1], 64)
	if err != nil {
		return
	}
	if f[0] == "I:" && f[2] == "LUFS" && v > -65 && v < 15 {
		p.Integrated = &v
	}
	if f[0] == "Peak:" && strings.HasPrefix(f[2], "dB") && v > -90 && v < 24 {
		p.Peak = &v
	}
}

func (p *WaveProfile) Response() platform.Fields {
	peaks := make([]float64, len(p.Bins))
	for i, v := range p.Bins {
		peaks[i] = float64(v) / 255
	}
	out := platform.Fields{"peaks": peaks}
	if p.Integrated != nil && p.Peak != nil {
		out["integrated"] = *p.Integrated
		out["samplePeak"] = math.Pow(10, *p.Peak/20)
	}
	if len(p.Pauses) > 0 {
		out["pauses"] = p.Pauses
	}
	return out
}

func MusicWave(a platform.AppRequest, id string) (any, error) {
	x, e := a.Get(id, false)
	if e != nil {
		return nil, e
	}
	if x.Kind != "track" && x.Kind != "episode" {
		return nil, platform.Missing
	}
	var owner, file string
	var size int64
	var data []byte
	e = a.Tx.QueryRowContext(a.Ctx, `SELECT f.owner,f.id,f.total,w.data FROM lifeos_file f LEFT JOIN music_envelope w ON w.file_id=f.id WHERE f.app='music' AND f.item=$1 AND f.slot='original' AND f.checksum<>''`, id).Scan(&owner, &file, &size, &data)
	if errors.Is(e, sql.ErrNoRows) {
		return platform.Done, nil
	}
	if e != nil {
		return nil, e
	}
	scope := "envelope/" + file
	var profile WaveProfile
	if data != nil {
		data, e = platform.AppSeal("music", owner, scope, data, false)
		if e != nil {
			return nil, e
		}
		// Old envelopes contained only 120 bytes. Refresh them once, while
		// preserving their waveform if analysis is busy or fails.
		if len(data) != 120 {
			if err := json.Unmarshal(data, &profile); err != nil {
				return nil, err
			}
			return profile.Response(), nil
		}
		profile.Bins = data
	}
	{
		select {
		case waveformSlot <- struct{}{}:
			defer func() { <-waveformSlot }()
		default:
			return profile.Response(), nil
		}
		ctx, cancel := context.WithTimeout(a.Ctx, 16*time.Second)
		defer cancel()
		reader := a
		reader.ID, reader.Ctx = owner, ctx
		source := &waveReader{a: reader, file: platform.AppFile{ID: file, Size: size}, remaining: size}
		var envelope WaveEnvelope
		cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "info", "-hide_banner", "-nostats", "-nostdin", "-threads", "1", "-protocol_whitelist", "pipe", "-format_whitelist", "mp3,flac,ogg,wav,aac,mov,mp4,m4a,3gp,3g2,mj2,matroska,webm", "-i", "pipe:0", "-map", "0:a:0", "-vn", "-af", "asetpts=PTS-STARTPTS,silencedetect=noise=-56dB:d=0.8,ebur128=peak=sample:framelog=verbose", "-ac", "1", "-ar", "2000", "-f", "s16le", "pipe:1")
		cmd.Stdin = source
		cmd.Stdout = &envelope
		var analysis WaveProfile
		cmd.Stderr = &analysis
		err := cmd.Run()
		if source.err != nil && ctx.Err() == nil {
			return nil, source.err
		}
		if err != nil || ctx.Err() != nil || source.remaining != 0 || source.buf.Len() != 0 {
			return profile.Response(), nil
		}
		analysis.Bins = envelope.Bins()
		if len(analysis.Bins) == 0 {
			return profile.Response(), nil
		}
		raw, e := json.Marshal(analysis)
		if e != nil {
			return nil, e
		}
		sealed, e := platform.AppSeal("music", owner, scope, raw, true)
		if e != nil {
			return nil, e
		}
		if _, e = a.Tx.ExecContext(ctx, "INSERT INTO music_envelope(file_id,data) VALUES($1,$2) ON CONFLICT(file_id) DO UPDATE SET data=EXCLUDED.data", file, sealed); e != nil {
			return nil, e
		}
		return analysis.Response(), nil
	}
}

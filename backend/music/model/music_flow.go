package model

import (
	"bytes"
	"context"
	"encoding/binary"
	"lifeos/backend/internal/platform"
	"math"
	"os/exec"
	"slices"
	"time"
)

type SonicProfile struct {
	Energy, Bpm float64 `json:"-"`
	Pitch       int     `json:"-"`
}

// Use a bounded excerpt, never a remote audio service. The pulse estimate
// measures onset periodicity. Pitch is a tonal centre, not a definitive key.
func MeasurePulse(raw []byte) SonicProfile {
	result := SonicProfile{Pitch: -1}
	frames := len(raw) / 160
	if frames < 300 {
		return result
	}
	envelope := make([]float64, frames)
	var prev, total float64
	for i := range frames {
		var power float64
		for j := range 80 {
			x := float64(int16(binary.LittleEndian.Uint16(raw[160*i+2*j:]))) / 32768
			power += x * x
		}
		total += power
		v := math.Log1p(power * 30)
		envelope[i] = max(0, v-prev)
		prev = v
	}
	result.Energy = math.Sqrt(total / float64(frames*80))
	var best float64
	for lag := 31; lag <= 90; lag++ {
		var v float64
		for i := lag; i < frames; i++ {
			v += envelope[i] * envelope[i-lag]
		}
		if v > best {
			best = v
			result.Bpm = 6000 / float64(lag)
		}
	}
	var chroma [12]float64
	for k := 0; k < 36; k++ {
		coeff := 2 * math.Cos(2*math.Pi*110*math.Exp2(float64(k)/12)/8000)
		for b := 0; b+4096 <= len(raw); b += 16384 {
			var u, v float64
			for n := 0; n < 4096; n += 2 {
				u, v = float64(int16(binary.LittleEndian.Uint16(raw[b+n:])))/32768+coeff*u-v, u
			}
			chroma[k%12] += math.Sqrt(max(0, u*u+v*v-coeff*u*v))
		}
	}
	peak := slices.Max(chroma[:])
	if peak > 0 {
		result.Pitch = slices.Index(chroma[:], peak)
	}
	return result
}

func PulseWorker(s *platform.Server, ctx context.Context) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		return
	}
	timer := time.NewTimer(12 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		local, cancel := context.WithTimeout(ctx, 20*time.Second)
		ok := pulseNext(s, local)
		cancel()
		delay := 2 * time.Minute
		if ok {
			delay = 8 * time.Second
		}
		timer.Reset(delay)
	}
}

func pulseNext(s *platform.Server, ctx context.Context) bool {
	var owner, file string
	var size int64
	err := s.Db.QueryRowContext(ctx, `SELECT f.owner,f.id,f.total FROM lifeos_file f JOIN lifeos_item i ON i.app=f.app AND i.id=f.item
 LEFT JOIN music_sonic m ON m.file_id=f.id
 WHERE f.app='music' AND f.slot='original' AND f.checksum<>'' AND i.kind='track' AND m.file_id IS NULL ORDER BY i.changed DESC LIMIT 1`).Scan(&owner, &file, &size)
	if err != nil {
		return false
	}
	var sample bytes.Buffer
	for part := int64(0); part*platform.AppChunk < min(size, 8<<20); part++ {
		var payload []byte
		if s.Db.QueryRowContext(ctx, "SELECT sealed FROM lifeos_file_part WHERE app='music' AND file_id=$1 AND part=$2", file, part).Scan(&payload) != nil {
			return false
		}
		data, e := platform.AppSeal("music", owner, platform.FileAAD(file, part), payload, false)
		if e != nil {
			return false
		}
		sample.Write(data)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-threads", "1", "-protocol_whitelist", "pipe", "-format_whitelist", "mp3,flac,ogg,wav,aac,mov,mp4,m4a,3gp,3g2,mj2,matroska,webm", "-i", "pipe:0", "-map", "0:a:0", "-vn", "-t", "32", "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
	cmd.Stdin = &sample
	raw, _ := cmd.Output()
	v := MeasurePulse(raw)
	_, err = s.Db.ExecContext(ctx, `INSERT INTO music_sonic(file_id,bpm,energy,pitch) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, file, v.Bpm, v.Energy, v.Pitch)
	return err == nil
}

func FlowOrder(ids []string, profiles map[string]SonicProfile, skip map[string]bool, mode string) []string {
	ranked, other, late := []string{}, []string{}, []string{}
	var peak float64
	for _, id := range ids {
		if skip[id] {
			late = append(late, id)
			continue
		}
		if v, ok := profiles[id]; ok {
			ranked = append(ranked, id)
			peak = max(peak, v.Energy)
		} else {
			other = append(other, id)
		}
	}
	out := []string{}
	count := len(ranked)
	var last SonicProfile
	for len(ranked) > 0 {
		best, score := 0, math.Inf(1)
		for j, id := range ranked {
			v := profiles[id]
			cost := 0.0
			if len(out) > 0 {
				cost = math.Abs(v.Energy-last.Energy)/peak + math.Abs(v.Bpm-last.Bpm)/100
				if mode == "harmonic" && last.Pitch >= 0 && v.Pitch >= 0 {
					steps := math.Abs(float64((7 * (v.Pitch - last.Pitch)) % 12))
					cost += min(steps, 12-steps) * .45
				}
			}
			if mode == "workout" {
				target := .24 + .76*math.Sin(math.Pi*float64(len(out))/float64(max(1, count-1)))
				cost = .22*cost + math.Abs(v.Energy/peak-target)
			}
			if cost < score {
				best, score = j, cost
			}
		}
		last = profiles[ranked[best]]
		out = append(out, ranked[best])
		ranked = slices.Delete(ranked, best, best+1)
	}
	return append(append(out, other...), late...)
}

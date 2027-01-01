package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os/exec"
	"slices"
	"time"
)

type sonicProfile struct {
	energy, bpm float64
	pitch       int
}

// Use a bounded excerpt, never a remote audio service. The pulse estimate
// measures onset periodicity. Pitch is a tonal centre, not a definitive key.
func measurePulse(raw []byte) sonicProfile {
	result := sonicProfile{pitch: -1}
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
	result.energy = math.Sqrt(total / float64(frames*80))
	var best float64
	for lag := 31; lag <= 90; lag++ {
		var v float64
		for i := lag; i < frames; i++ {
			v += envelope[i] * envelope[i-lag]
		}
		if v > best {
			best = v
			result.bpm = 6000 / float64(lag)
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
		result.pitch = slices.Index(chroma[:], peak)
	}
	return result
}

func (s *server) pulseWorker(ctx context.Context) {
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
		ok := s.pulseNext(local)
		cancel()
		delay := 2 * time.Minute
		if ok {
			delay = 8 * time.Second
		}
		timer.Reset(delay)
	}
}

func (s *server) pulseNext(ctx context.Context) bool {
	var owner, file string
	var size int64
	err := s.db.QueryRowContext(ctx, `SELECT f.owner,f.id,f.total FROM lifeos_file f JOIN lifeos_item i ON i.app=f.app AND i.id=f.item
 LEFT JOIN music_sonic m ON m.file_id=f.id
 WHERE f.app='music' AND f.slot='original' AND f.checksum<>'' AND i.kind='track' AND m.file_id IS NULL ORDER BY i.changed DESC LIMIT 1`).Scan(&owner, &file, &size)
	if err != nil {
		return false
	}
	var sample bytes.Buffer
	for part := int64(0); part*appChunk < min(size, 8<<20); part++ {
		var payload []byte
		if s.db.QueryRowContext(ctx, "SELECT sealed FROM lifeos_file_part WHERE app='music' AND file_id=$1 AND part=$2", file, part).Scan(&payload) != nil {
			return false
		}
		data, e := appSeal("music", owner, fileAAD(file, part), payload, false)
		if e != nil {
			return false
		}
		sample.Write(data)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-threads", "1", "-protocol_whitelist", "pipe", "-format_whitelist", "mp3,flac,ogg,wav,aac,mov,mp4,m4a,3gp,3g2,mj2,matroska,webm", "-i", "pipe:0", "-map", "0:a:0", "-vn", "-t", "32", "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
	cmd.Stdin = &sample
	raw, _ := cmd.Output()
	v := measurePulse(raw)
	_, err = s.db.ExecContext(ctx, `INSERT INTO music_sonic(file_id,bpm,energy,pitch) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, file, v.bpm, v.energy, v.pitch)
	return err == nil
}

func mixFlow(a appRequest, in musicInput) (any, error) {
	if len(in.IDs) < 1 || len(in.IDs) > 500 || !slices.Contains([]string{"smooth", "workout", "harmonic"}, in.Event) {
		return nil, bad("Choose a transition style")
	}
	rows, e := a.tx.QueryContext(a.ctx, `SELECT i.id,m.bpm,m.energy,m.pitch FROM lifeos_item i JOIN members o ON i.owner=o.id AND o.active
 JOIN lifeos_file f ON f.app=i.app AND f.item=i.id AND f.slot='original' JOIN music_sonic m ON m.file_id=f.id
 WHERE i.app='music' AND i.kind='track' AND (i.owner=$1 OR i.audience='household') AND i.id=ANY($2) AND m.energy>0`, a.ID, in.IDs)
	if e != nil {
		return nil, e
	}
	profiles := map[string]sonicProfile{}
	for rows.Next() {
		var id string
		var p sonicProfile
		if e = rows.Scan(&id, &p.bpm, &p.energy, &p.pitch); e != nil {
			rows.Close()
			return nil, e
		}
		profiles[id] = p
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	// Group heartbeats into visits. Only repeatedly short listens count.
	rows, e = a.tx.QueryContext(a.ctx, `WITH beats AS(SELECT item,seconds,at_time,lag(at_time) OVER (PARTITION BY item ORDER BY at_time) AS previous FROM music_listens WHERE member=$1 AND item=ANY($2) AND at_time>now()-interval '90 days'),
 visits AS(SELECT *,sum(CASE WHEN previous IS NULL OR at_time-previous>interval '140 seconds' THEN 1 ELSE 0 END) OVER(PARTITION BY item ORDER BY at_time) AS visit FROM beats),
 durations AS(SELECT item,visit,sum(seconds) AS duration FROM visits GROUP BY item,visit)
 SELECT item FROM durations GROUP BY item HAVING count(*)>=3 AND avg((duration<15)::int)>=0.67`, a.ID, in.IDs)
	if e != nil {
		return nil, e
	}
	skip := map[string]bool{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return nil, e
		}
		skip[id] = true
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	sequence := flowOrder(in.IDs, profiles, skip, in.Event)
	return fields{"ids": sequence, "measured": len(profiles), "skipped": len(skip)}, nil
}
func flowOrder(ids []string, profiles map[string]sonicProfile, skip map[string]bool, mode string) []string {
	ranked, other, late := []string{}, []string{}, []string{}
	var peak float64
	for _, id := range ids {
		if skip[id] {
			late = append(late, id)
			continue
		}
		if v, ok := profiles[id]; ok {
			ranked = append(ranked, id)
			peak = max(peak, v.energy)
		} else {
			other = append(other, id)
		}
	}
	out := []string{}
	count := len(ranked)
	var last sonicProfile
	for len(ranked) > 0 {
		best, score := 0, math.Inf(1)
		for j, id := range ranked {
			v := profiles[id]
			cost := 0.0
			if len(out) > 0 {
				cost = math.Abs(v.energy-last.energy)/peak + math.Abs(v.bpm-last.bpm)/100
				if mode == "harmonic" && last.pitch >= 0 && v.pitch >= 0 {
					steps := math.Abs(float64((7 * (v.pitch - last.pitch)) % 12))
					cost += min(steps, 12-steps) * .45
				}
			}
			if mode == "workout" {
				target := .24 + .76*math.Sin(math.Pi*float64(len(out))/float64(max(1, count-1)))
				cost = .22*cost + math.Abs(v.energy/peak-target)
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

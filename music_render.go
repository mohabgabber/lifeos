package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

func audioEncoderAvailable() bool {
	u, err := url.Parse(os.Getenv("LIFEOS_MUSIC_WORKER"))
	return err == nil && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "audio-encoder" || u.Hostname() == "127.0.0.1")) && len(os.Getenv("MUSIC_WORKER_KEY")) >= 32
}

func musicConvert(a appRequest, in musicInput) (any, error) {
	if !slices.Contains(musicProfiles, in.Slot) {
		return nil, bad("Choose an available bitrate")
	}
	x, err := a.get(in.ID, true)
	if err != nil {
		return nil, err
	}
	if x.Kind != "track" && x.Kind != "episode" {
		return nil, missing
	}
	var size int64
	err = a.tx.QueryRowContext(a.ctx, "SELECT total FROM lifeos_file WHERE app='music' AND item=$1 AND slot=$2 AND checksum<>''", x.ID, in.Slot).Scan(&size)
	if err == nil {
		return fields{"status": "ready", "size": size}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if !x.Owned {
		return nil, forbidden
	}
	var audio recording
	if err = json.Unmarshal(x.Data, &audio); err != nil {
		return nil, err
	}
	rate, _ := strconv.Atoi(in.Slot)
	if !audio.Lossless && (audio.Bitrate == 0 || audio.Bitrate <= rate) {
		return nil, bad("Keep the original when source quality is unknown or lower")
	}
	if !audioEncoderAvailable() {
		return nil, problem{503, "Audio conversion is unavailable. Play the original instead."}
	}
	var state string
	err = a.tx.QueryRowContext(a.ctx, "SELECT status FROM music_conversions WHERE item=$1 AND profile=$2", x.ID, in.Slot).Scan(&state)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if state == "working" || state == "queued" {
		return fields{"status": state}, nil
	}
	ticket, err := a.ticket(x.ID, "original", false)
	if err != nil {
		return nil, err
	}
	path := ticket["path"].(string)
	token := digest(path[strings.LastIndexByte(path, '/')+1:])
	_, err = a.tx.ExecContext(a.ctx, `INSERT INTO music_conversions(id,item,profile,status,session_key,ticket)
 VALUES($1,$2,$3,'queued',$4,$5) ON CONFLICT(item,profile) DO UPDATE SET id=$1,status='queued',session_key=$4,ticket=$5,touched=now()`, randomID(), x.ID, in.Slot, a.Session, token)
	return fields{"status": "queued"}, err
}

func (s *server) musicWorker(ctx context.Context) {
	tick := time.NewTicker(4 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		_, _ = s.db.ExecContext(ctx, `UPDATE music_conversions SET status='failed',session_key='',ticket='' WHERE status='working' AND touched < now()-interval '32 minutes'`)
		var job, item, profile string
		f := appStream{app: "music", index: -1, db: s.db}
		err := s.db.QueryRowContext(ctx, `UPDATE music_conversions SET status='working',touched=now() WHERE id=(
   SELECT id FROM music_conversions WHERE status='queued' ORDER BY touched FOR UPDATE SKIP LOCKED LIMIT 1)
   RETURNING id,item,profile,session_key,ticket`).Scan(&job, &item, &profile, &f.session, &f.token)
		if err != nil {
			continue
		}
		local, cancel := context.WithTimeout(ctx, 30*time.Minute)
		f.ctx = local
		err = s.renderAudio(&f, job, item, profile)
		cancel()
		if err != nil {
			_, _ = s.db.ExecContext(ctx, "UPDATE music_conversions SET status='failed',session_key='',ticket='' WHERE id=$1 AND status='working'", job)
		}
		_, _ = s.db.ExecContext(ctx, "DELETE FROM lifeos_file_ticket WHERE app='music' AND token=$1", f.token)
	}
}

func (s *server) renderAudio(f *appStream, job, item, profile string) error {
	if !slices.Contains(musicProfiles, profile) {
		return forbidden
	}
	ctx := f.ctx
	const selectSource = "SELECT f.owner,f.id,f.total,coalesce(p.quota_mb,2048)" + appFileACL + " AND f.item=$4 AND f.slot='original' AND f.owner=s.member"
	var quota int
	if err := s.db.QueryRowContext(ctx, selectSource, f.app, f.token, f.session, item).Scan(&f.owner, &f.id, &f.size, &quota); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(os.Getenv("LIFEOS_MUSIC_WORKER"), "/")+"/audio/"+profile, f)
	if err != nil {
		return err
	}
	req.ContentLength = f.size
	req.Header.Set("Authorization", "Bearer "+os.Getenv("MUSIC_WORKER_KEY"))
	client := http.Client{Transport: &http.Transport{DisableCompression: true, DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength < 32 || res.ContentLength > 1<<30 || res.Header.Get("Content-Type") != "audio/mpeg" {
		return errors.New("invalid audio response")
	}
	// Publish only a complete derivative. The source remains untouched even on
	// cancellation, lock, revocation or a truncated encoder response.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id, owner string
	var size int64
	if err = tx.QueryRowContext(ctx, selectSource, f.app, f.token, f.session, item).Scan(&owner, &id, &size, &quota); err != nil {
		return err
	}
	if id != f.id || owner != f.owner || size != f.size {
		return forbidden
	}
	a := appRequest{ctx, tx, appSession{member: member{ID: owner}, App: "music", Session: f.session, Quota: quota}}
	if _, err = a.get(item, true); err != nil {
		return err
	}
	file, err := a.beginFile(item, profile, job, res.ContentLength)
	if err != nil {
		return err
	}
	sum := sha256.New()
	buf := make([]byte, appChunk)
	for file.Received < file.Size {
		b := buf[:min(appChunk, file.Size-file.Received)]
		if _, err = io.ReadFull(res.Body, b); err != nil {
			return err
		}
		if file.Received == 0 {
			if _, mime := inspectAudio(b, file.Size); mime != "audio/mpeg" {
				return errors.New("invalid MP3 encoding")
			}
		}
		sum.Write(b)
		if err = a.writeFile(file, b); err != nil {
			return err
		}
		file.Received += int64(len(b))
	}
	if err = tx.QueryRowContext(ctx, selectSource, f.app, f.token, f.session, item).Scan(&owner, &id, &size, &quota); err != nil {
		return err
	}
	if err = a.publishFile(file, "audio/mpeg", hex.EncodeToString(sum.Sum(nil))); err != nil {
		return err
	}
	resJob, err := tx.ExecContext(ctx, "UPDATE music_conversions SET status='ready',session_key='',ticket='',touched=now() WHERE id=$1 AND status='working'", job)
	if err != nil {
		return err
	}
	if n, _ := resJob.RowsAffected(); n != 1 {
		return missing
	}
	return tx.Commit()
}

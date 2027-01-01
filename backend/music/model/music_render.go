package model

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"lifeos/backend/internal/platform"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
)

func AudioEncoderAvailable() bool {
	u, err := url.Parse(os.Getenv("LIFEOS_MUSIC_WORKER"))
	return err == nil && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "audio-encoder" || u.Hostname() == "127.0.0.1")) && len(os.Getenv("MUSIC_WORKER_KEY")) >= 32
}

func MusicWorker(s *platform.Server, ctx context.Context) {
	tick := time.NewTicker(4 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		_, _ = s.Db.ExecContext(ctx, `UPDATE music_conversions SET status='failed',session_key='',ticket='' WHERE status='working' AND touched < now()-interval '32 minutes'`)
		var job, item, profile string
		f := platform.AppStream{App: "music", Index: -1, Db: s.Db}
		err := s.Db.QueryRowContext(ctx, `UPDATE music_conversions SET status='working',touched=now() WHERE id=(
   SELECT id FROM music_conversions WHERE status='queued' ORDER BY touched FOR UPDATE SKIP LOCKED LIMIT 1)
   RETURNING id,item,profile,session_key,ticket`).Scan(&job, &item, &profile, &f.Session, &f.Token)
		if err != nil {
			continue
		}
		local, cancel := context.WithTimeout(ctx, 30*time.Minute)
		f.Ctx = local
		err = RenderAudio(s, &f, job, item, profile)
		cancel()
		if err != nil {
			_, _ = s.Db.ExecContext(ctx, "UPDATE music_conversions SET status='failed',session_key='',ticket='' WHERE id=$1 AND status='working'", job)
		}
		_, _ = s.Db.ExecContext(ctx, "DELETE FROM lifeos_file_ticket WHERE app='music' AND token=$1", f.Token)
	}
}

func RenderAudio(s *platform.Server, f *platform.AppStream, job, item, profile string) error {
	if !slices.Contains(MusicProfiles, profile) {
		return platform.Forbidden
	}
	ctx := f.Ctx
	const selectSource = "SELECT f.owner,f.id,f.total,coalesce(p.quota_mb,2048)" + platform.AppFileACL + " AND f.item=$4 AND f.slot='original' AND f.owner=s.member"
	var quota int
	if err := s.Db.QueryRowContext(ctx, selectSource, f.App, f.Token, f.Session, item).Scan(&f.Owner, &f.Id, &f.Size, &quota); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(os.Getenv("LIFEOS_MUSIC_WORKER"), "/")+"/audio/"+profile, f)
	if err != nil {
		return err
	}
	req.ContentLength = f.Size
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
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id, owner string
	var size int64
	if err = tx.QueryRowContext(ctx, selectSource, f.App, f.Token, f.Session, item).Scan(&owner, &id, &size, &quota); err != nil {
		return err
	}
	if id != f.Id || owner != f.Owner || size != f.Size {
		return platform.Forbidden
	}
	a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: platform.Member{ID: owner}, App: "music", Session: f.Session, Quota: quota}}
	if _, err = a.Get(item, true); err != nil {
		return err
	}
	file, err := a.BeginFile(item, profile, job, res.ContentLength)
	if err != nil {
		return err
	}
	sum := sha256.New()
	buf := make([]byte, platform.AppChunk)
	for file.Received < file.Size {
		b := buf[:min(platform.AppChunk, file.Size-file.Received)]
		if _, err = io.ReadFull(res.Body, b); err != nil {
			return err
		}
		if file.Received == 0 {
			if _, mime := InspectAudio(b, file.Size); mime != "audio/mpeg" {
				return errors.New("invalid MP3 encoding")
			}
		}
		sum.Write(b)
		if err = a.WriteFile(file, b); err != nil {
			return err
		}
		file.Received += int64(len(b))
	}
	if err = tx.QueryRowContext(ctx, selectSource, f.App, f.Token, f.Session, item).Scan(&owner, &id, &size, &quota); err != nil {
		return err
	}
	if err = a.PublishFile(file, "audio/mpeg", hex.EncodeToString(sum.Sum(nil))); err != nil {
		return err
	}
	resJob, err := tx.ExecContext(ctx, "UPDATE music_conversions SET status='ready',session_key='',ticket='',touched=now() WHERE id=$1 AND status='working'", job)
	if err != nil {
		return err
	}
	if n, _ := resJob.RowsAffected(); n != 1 {
		return platform.Missing
	}
	return tx.Commit()
}

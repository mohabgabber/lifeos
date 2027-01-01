package model

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image/jpeg"
	"io"
	"lifeos/backend/internal/platform"
	"math"
	"strconv"
	"time"
)

// Never submit a private title, identifier or frame to a catalog. The only
// source is a loopback range reader over this owner's encrypted chunks.
func extractPrivateFrame(s *platform.Server, ctx context.Context, x CinemaTitle) ([]byte, error) {
	input, closeSource, err := movieRangeSource(ctx, x.Mime, func(c context.Context) io.ReadSeeker {
		return io.NewSectionReader(&scanReader{ctx: c, s: s, x: x, hidden: true}, 0, x.Size)
	})
	if err != nil {
		return nil, err
	}
	defer closeSource()
	info, err := probeLive(ctx, input)
	if err != nil {
		return nil, err
	}
	points := []float64{15, 4, 0}
	if d := info.Seconds; d > 0 && !math.IsInf(d, 0) {
		points = []float64{d * .28, d * .53, d * .69, 0}
	}
	var best []byte
	bestScore := 0.0
	for _, at := range points {
		if ctx.Err() != nil {
			break
		}
		args := append([]string{}, input[:len(input)-2]...)
		args = append(args, "-nostdin", "-threads", "1", "-filter_threads", "1")
		if at > 0 {
			args = append(args, "-ss", strconv.FormatFloat(at, 'f', 3, 64))
		}
		args = append(args, input[len(input)-2:]...)
		b, e := movieProbe(ctx, "ffmpeg", append(args, "-map", "0:V:0", "-frames:v", "1", "-an", "-sn", "-dn", "-vf", "scale=640:480:force_original_aspect_ratio=decrease", "-c:v", "mjpeg", "-threads", "1", "-q:v", "5", "-f", "image2pipe", "pipe:1")...)
		if e != nil || len(b) == 0 {
			continue
		}
		if score := FrameInterest(b); score > bestScore {
			best, bestScore = b, score
			if score >= 30 {
				break
			}
		}
	}
	if len(best) == 0 {
		return nil, platform.Missing
	}
	return best, nil
}

// Favor images with detail away from letterboxing. A mostly black title
// card scores poorly even if a few bright letters have high contrast.
func FrameInterest(b []byte) float64 {
	im, e := jpeg.Decode(bytes.NewReader(b))
	if e != nil {
		return 0
	}
	r := im.Bounds()
	var sum, sq, n, lit float64
	for y := r.Dy() / 8; y < r.Dy()*7/8; y += 4 {
		for x := 0; x < r.Dx(); x += 4 {
			red, g, blue, _ := im.At(x, y).RGBA()
			v := float64(3*red+6*g+blue) / 2570
			sum += v
			sq += v * v
			n++
			if v > 16 && v < 246 {
				lit++
			}
		}
	}
	if n == 0 || lit < n*.09 {
		return 0
	}
	return (1 + math.Sqrt(max(0, sq/n-sum*sum/(n*n)))) * lit / n
}

// A short database lease allows a replacement server to resume after a
// restart. Never hold a transaction during decoding. Originals are immutable.
func PrivateFrameJob(s *platform.Server, ctx context.Context) (bool, error) {
	var x CinemaTitle
	err := s.Db.QueryRowContext(ctx, `WITH candidate AS (
 SELECT o.id,o.owner,o.bytes,o.media_type FROM cinema_objects o
 JOIN members m ON m.id=o.owner AND m.active
 LEFT JOIN cinema_private_frames f ON f.item=o.id
 WHERE o.concealed AND o.state='ready' AND o.purpose='video'
 AND f.image IS NULL AND (f.due IS NULL OR f.due<=now())
 ORDER BY o.created DESC LIMIT 1 FOR UPDATE OF o SKIP LOCKED
 ), claim AS (
 INSERT INTO cinema_private_frames(item,due) SELECT id,now()+interval '2 minutes' FROM candidate
 ON CONFLICT(item) DO UPDATE SET due=excluded.due WHERE cinema_private_frames.image IS NULL AND cinema_private_frames.due<=now()
 RETURNING item)
 SELECT id,owner,bytes,media_type FROM candidate JOIN claim ON claim.item=candidate.id`).Scan(&x.ID, &x.Owner, &x.Size, &x.Mime)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	probe, cancel := context.WithTimeout(ctx, 45*time.Second)
	raw, err := extractPrivateFrame(s, probe, x)
	cancel()
	if err != nil {
		_, e := s.Db.ExecContext(ctx, "UPDATE cinema_private_frames SET due=now()+interval '24 hours' WHERE item=$1 AND image IS NULL", x.ID)
		return true, e
	}
	sealed, err := CinemaCrypt(x.Owner, true, "thumbnail/"+x.ID, raw, true)
	if err != nil {
		return true, err
	}
	_, err = s.Db.ExecContext(ctx, "UPDATE cinema_private_frames SET image=$2 WHERE item=$1 AND image IS NULL", x.ID, sealed)
	return true, err
}

func PrivateFrameWorker(s *platform.Server, ctx context.Context) {
	delay := time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		ok, err := PrivateFrameJob(s, ctx)
		delay = 15 * time.Second
		if ok && err == nil {
			delay = 400 * time.Millisecond
		}
	}
}

const frameScope = ` FROM cinema_private_frames f JOIN cinema_objects o ON f.item=o.id
 WHERE o.owner=$1 AND o.concealed AND o.state='ready' AND o.purpose='video' AND f.image IS NOT NULL`

func PrivateFrameIDs(ctx context.Context, tx *sql.Tx, a CinemaActor) ([]string, error) {
	if !a.Hidden() || a.Restricted || a.Age < 18 {
		return nil, platform.Forbidden
	}
	rows, e := tx.QueryContext(ctx, "SELECT f.item"+frameScope, a.ID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func PrivateFrame(ctx context.Context, tx *sql.Tx, a CinemaActor, id string) (any, error) {
	if !a.Hidden() || a.Restricted || a.Age < 18 {
		return nil, platform.Forbidden
	}
	if id == "" {
		ids, err := PrivateFrameIDs(ctx, tx, a)
		return platform.Fields{"thumbnails": ids}, err
	}
	var cipher []byte
	err := tx.QueryRowContext(ctx, "SELECT f.image"+frameScope+" AND f.item=$2", a.ID, id).Scan(&cipher)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platform.Missing
	}
	if err != nil {
		return nil, err
	}
	raw, err := CinemaCrypt(a.ID, true, "thumbnail/"+id, cipher, false)
	return platform.Fields{"image": raw}, err
}

package model

import (
	"bytes"
	"context"
	"golang.org/x/image/draw"
	"image"
	"image/jpeg"
)

// Only the server sees the publisher URL. Keep one encrypted, display-sized
// cover for each owned show. A replaced URL invalidates the previous bytes.
var podcastScalers = make(chan struct{}, 2)

func CompactPodcastCover(ctx context.Context, raw []byte) ([]byte, error) {
	select {
	case podcastScalers <- struct{}{}:
		defer func() { <-podcastScalers }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	cfg, kind, e := image.DecodeConfig(bytes.NewReader(raw))
	if e != nil || cfg.Width <= 0 || cfg.Height <= 0 || max(cfg.Width, cfg.Height) > 10000 || int64(cfg.Width)*int64(cfg.Height) > 24000000 {
		return nil, PodcastUnavailable
	}
	long := max(cfg.Width, cfg.Height)
	if long <= 512 && kind == "jpeg" && len(raw) < 128<<10 {
		return raw, nil
	}
	src, _, e := image.Decode(bytes.NewReader(raw))
	if e != nil {
		return nil, PodcastUnavailable
	}
	d := min(long, 512)
	dst := image.NewRGBA(image.Rect(0, 0, max(1, cfg.Width*d/long), max(1, cfg.Height*d/long)))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var b bytes.Buffer
	e = jpeg.Encode(&b, dst, &jpeg.Options{Quality: 85})
	return b.Bytes(), e
}

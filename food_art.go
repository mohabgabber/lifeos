package main

import (
	"bytes"
	"context"
	"image/jpeg"
	"io"
	"net/http"
	"regexp"
	"time"
)

// The batch job is the only place we contact the image host. No member
// searches, private label corrections, images or credentials are sent.
var productArtURL = regexp.MustCompile(`^https://images\.openfoodfacts\.org/images/products/[0-9/]+/front[_.a-z0-9-]+\.jpg$`)

func (s *server) refreshProductArt(ctx context.Context, c *http.Client, products []productRow) {
	for _, r := range products {
		if !productArtURL.MatchString(r.Image) || !validGTIN.MatchString(r.Code) {
			continue
		}
		code, hash := "off-"+r.Code, digest(r.Image)
		var pending bool
		if s.db.QueryRowContext(ctx, "SELECT photo_id IS DISTINCT FROM $1 AND item->>'picture'=$1 FROM food_label_catalog WHERE code=$2", hash, code).Scan(&pending) != nil || !pending {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		req, err := http.NewRequestWithContext(ctx, "GET", r.Image, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "LifeOS/2.8.0")
		resp, err := c.Do(req)
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || len(data) > 65536 {
			continue
		}
		config, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || config.Width > 500 || config.Height > 500 {
			continue
		}
		if _, err = jpeg.Decode(bytes.NewReader(data)); err != nil {
			continue
		}
		_, _ = s.db.ExecContext(ctx, "UPDATE food_label_catalog SET photo_id=$1,photo_data=$2 WHERE code=$3 AND item->>'picture'=$1", hash, data, code)
	}
}
func (s *server) productArt(w http.ResponseWriter, r *http.Request) {
	if !s.hasSession(r) {
		fail(w, unauthenticated)
		return
	}
	code, hash := r.PathValue("code"), r.PathValue("picture")
	var b []byte
	if len(code) > 18 || len(hash) != 64 || s.db.QueryRowContext(r.Context(), "SELECT photo_data FROM food_label_catalog WHERE code=$1 AND photo_id=$2", code, hash).Scan(&b) != nil || len(b) == 0 {
		fail(w, missing)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	w.Header().Set("X-Attribution", "Open Food Facts contributors, CC BY-SA 3.0")
	_, _ = w.Write(b)
}

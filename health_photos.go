package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

const photoKind = "progress-photo"
const progressBytes = 10 << 20

var progressDecoders = make(chan struct{}, 2)

type progressPhoto struct {
	Day   string `json:"day"`
	Angle string `json:"angle"`
}
type photoRecord struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	progressPhoto
}

func (p progressPhoto) valid() bool {
	_, err := time.Parse(time.DateOnly, p.Day)
	return err == nil && slices.Contains([]string{"front", "side", "back", "other"}, p.Angle)
}

// Only decoded pixels are kept. Apply phone orientation before resizing, then
// encode a clean JPEG so GPS tags, embedded thumbnails and filenames are lost.
func progressJPEG(source image.Image, orientation, edge int) ([]byte, error) {
	bounds := source.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	width, height := w, h
	if orientation >= 5 {
		width, height = h, w
	}
	denominator := max(width, height, edge)
	width, height = max(1, width*edge/denominator), max(1, height*edge/denominator)
	fullW, fullH := w, h
	if orientation >= 5 {
		fullW, fullH = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			var red, green, blue, count uint64
			for sy := y * fullH / height; sy < (y+1)*fullH/height; sy++ {
				for sx := x * fullW / width; sx < (x+1)*fullW/width; sx++ {
					u, v := originalPixel(sx, sy, w, h, orientation)
					r, g, b, a := source.At(bounds.Min.X+u, bounds.Min.Y+v).RGBA()
					red += uint64(r + 65535 - a)
					green += uint64(g + 65535 - a)
					blue += uint64(b + 65535 - a)
					count += 257
				}
			}
			out.SetRGBA(x, y, color.RGBA{R: uint8(red / count), G: uint8(green / count), B: uint8(blue / count), A: 255})
		}
	}
	var outBytes bytes.Buffer
	err := jpeg.Encode(&outBytes, out, &jpeg.Options{Quality: 87})
	return outBytes.Bytes(), err
}

func prepareProgressPhoto(r *http.Request) ([]byte, []byte, error) {
	return preparePhoto(r.Body, 1920, 320)
}

func preparePhoto(body io.Reader, edge, thumb int) ([]byte, []byte, error) {
	invalid := bad("Choose a JPEG or PNG up to 10 MiB and 20 megapixels")
	select {
	case progressDecoders <- struct{}{}:
		defer func() { <-progressDecoders }()
	default:
		return nil, nil, problem{503, "Try again after the current photos finish"}
	}
	data, err := io.ReadAll(io.LimitReader(body, progressBytes+1))
	if err != nil || len(data) > progressBytes {
		return nil, nil, invalid
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "jpeg" && format != "png" || cfg.Width < 1 || cfg.Height < 1 || max(cfg.Width, cfg.Height) > 8192 || cfg.Width*cfg.Height > 20_000_000 {
		return nil, nil, invalid
	}
	source, actual, err := image.Decode(bytes.NewReader(data))
	if err != nil || actual != format || source.Bounds().Dx() != cfg.Width || source.Bounds().Dy() != cfg.Height {
		return nil, nil, invalid
	}
	orientation := jpegOrientation(data)
	photo, err := progressJPEG(source, orientation, edge)
	if err != nil {
		return nil, nil, invalid
	}
	if thumb == 0 {
		return photo, nil, nil
	}
	preview, err := progressJPEG(source, orientation, thumb)
	if err != nil {
		return nil, nil, invalid
	}
	return photo, preview, nil
}

func healthPhotos(a appRequest, op string, r *http.Request) (any, error) {
	if op == "photo-add" {
		p := progressPhoto{Day: r.Header.Get("X-Photo-Day"), Angle: r.Header.Get("X-Photo-Angle")}
		if !p.valid() {
			return nil, bad("Choose a date and a view")
		}
		photo, thumb, err := prepareProgressPhoto(r)
		if err != nil {
			return nil, err
		}
		// A retry on a slow link must not create a duplicate. Scope the opaque
		// identity to this member, the capture date and the chosen view.
		key, err := appProof(a.App, a.ID, "progress-photo", p.Day+"/"+p.Angle+"/"+digest(string(photo)))
		if err != nil {
			return nil, err
		}
		id := digest(key)
		if _, err = a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,174))", id); err != nil {
			return nil, err
		}
		existing, err := a.get(id, false)
		if err == nil {
			if existing.Owned && existing.Kind == photoKind {
				return photoRecord{id, existing.Version, p}, nil
			}
			return nil, missing
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		item, err := a.save(appItem{ID: id, Kind: photoKind, Audience: "private"}, p)
		if err != nil {
			return nil, err
		}
		if err = storeAppAsset(a, id, "photo", "image/jpeg", photo); err != nil {
			return nil, err
		}
		if err = storeAppAsset(a, id, "preview", "image/jpeg", thumb); err != nil {
			return nil, err
		}
		return photoRecord{id, item.Version, p}, nil
	}
	var in struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
		Confirm bool   `json:"confirm"`
		Preview bool   `json:"preview"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if op == "photos" {
		photos := []photoRecord{}
		cursor := ""
		for {
			items, next, err := a.items([]string{photoKind}, cursor)
			if err != nil {
				return nil, err
			}
			for _, x := range items {
				if !x.Owned || x.Audience != "private" {
					continue
				}
				row := photoRecord{ID: x.ID, Version: x.Version}
				if err = json.Unmarshal(x.Data, &row.progressPhoto); err != nil {
					return nil, err
				}
				photos = append(photos, row)
			}
			if next == "" {
				break
			}
			cursor = next
		}
		slices.SortStableFunc(photos, func(i, j photoRecord) int { return strings.Compare(j.Day, i.Day) })
		return fields{"photos": photos}, nil
	}
	x, err := a.get(in.ID, op == "photo-remove")
	if err != nil {
		return nil, err
	}
	if !x.Owned || x.Kind != photoKind || x.Audience != "private" {
		return nil, missing
	}
	switch op {
	case "photo-remove":
		if !in.Confirm {
			return nil, bad("Confirm removing this photo")
		}
		return done, a.erase(x.ID, in.Version)
	case "photo-view":
		slot := "photo"
		if in.Preview {
			slot = "preview"
		}
		return a.ticket(x.ID, slot, false)
	}
	return nil, missing
}

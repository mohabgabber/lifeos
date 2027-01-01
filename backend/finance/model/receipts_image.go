package model

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"lifeos/backend/internal/platform"
	"math"
	"net/url"
	"strconv"
	"strings"
)

// Only the JPEG APP1 orientation tag is needed. All offsets are relative
// to a bounded TIFF segment and malformed metadata falls back to normal.
func JpegOrientation(data []byte) int {
	if !bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
		return 1
	}
	data = data[2:]
	for len(data) >= 4 && data[0] == 0xff {
		marker := data[1]
		if marker == 0xda || marker == 0xd9 {
			break
		}
		size := int(binary.BigEndian.Uint16(data[2:4]))
		if size < 2 || size > len(data)-2 {
			break
		}
		segment := data[4 : 2+size]
		data = data[2+size:]
		if marker != 0xe1 || len(segment) < 16 || !bytes.HasPrefix(segment, []byte("Exif\x00\x00")) {
			continue
		}
		tiff := segment[6:]
		var order binary.ByteOrder
		switch string(tiff[:4]) {
		case "MM\x00*":
			order = binary.BigEndian
		case "II*\x00":
			order = binary.LittleEndian
		default:
			continue
		}
		offset := order.Uint32(tiff[4:8])
		if offset < 8 || offset > uint32(len(tiff)-2) {
			continue
		}
		entries := tiff[offset:]
		count := int(order.Uint16(entries))
		for i := 0; i < count && 2+(i+1)*12 <= len(entries); i++ {
			tag := entries[2+i*12:]
			if order.Uint16(tag) == 0x0112 && order.Uint16(tag[2:]) == 3 && order.Uint32(tag[4:]) == 1 {
				v := int(order.Uint16(tag[8:]))
				if v >= 1 && v <= 8 {
					return v
				}
			}
		}
	}
	return 1
}

// Convert an oriented pixel back to its coordinates in the unmodified file.
func OriginalPixel(x, y, w, h, orientation int) (int, int) {
	switch orientation {
	case 2:
		return w - 1 - x, y
	case 3:
		return w - 1 - x, h - 1 - y
	case 4:
		return x, h - 1 - y
	case 5:
		return y, x
	case 6:
		return y, h - 1 - x
	case 7:
		return w - 1 - y, h - 1 - x
	case 8:
		return w - 1 - y, x
	default:
		return x, y
	}
}

type scanCrop struct{ X, Y, Width, Height float64 }

func ScanImage(ctx context.Context, data []byte, form url.Values) ([]byte, error) {
	rotation := 0
	if raw := form.Get("rotate"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || (n != 0 && n != 90 && n != 180 && n != 270) {
			return nil, platform.Bad("Choose a 90 degree rotation")
		}
		rotation = n
	}
	angle := 0.0
	if raw := form.Get("straighten"); raw != "" {
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(n) || math.Abs(n) > 15 {
			return nil, platform.Bad("Straighten between -15 and 15 degrees")
		}
		angle = n
	}
	crop := scanCrop{Width: 100, Height: 100}
	if raw := form.Get("crop"); raw != "" {
		crop = scanCrop{}
		decoder := json.NewDecoder(strings.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&crop) != nil || decoder.Decode(new(any)) != io.EOF || crop.X < 0 || crop.Y < 0 || crop.Width <= 0 || crop.Height <= 0 ||
			crop.X+crop.Width > 100.000001 || crop.Y+crop.Height > 100.000001 {
			return nil, platform.Bad("Crop within the image using percentages")
		}
	}
	orientation := JpegOrientation(data)
	if orientation == 1 && rotation == 0 && angle == 0 && crop == (scanCrop{Width: 100, Height: 100}) {
		return data, nil
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, platform.Bad("The scanner could not open this image")
	}
	w, h := source.Bounds().Dx(), source.Bounds().Dy()
	gray := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(gray, gray.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(gray, gray.Bounds(), source, source.Bounds().Min, draw.Over)
	ow, oh := w, h
	if orientation >= 5 {
		ow, oh = h, w
	}
	width, height := ow, oh
	if rotation == 90 || rotation == 270 {
		width, height = oh, ow
	}
	left, top := int(crop.X*float64(width)/100), int(crop.Y*float64(height)/100)
	right := min(width, int(math.Ceil((crop.X+crop.Width)*float64(width)/100)))
	bottom := min(height, int(math.Ceil((crop.Y+crop.Height)*float64(height)/100)))
	if right <= left || bottom <= top {
		return nil, platform.Bad("Select a larger crop")
	}
	result := image.NewGray(image.Rect(0, 0, right-left, bottom-top))
	cx, cy := float64(left+right-1)/2, float64(top+bottom-1)/2
	sin, cos := math.Sincos(angle * math.Pi / 180)
	turn := map[int]int{0: 1, 90: 6, 180: 3, 270: 8}[rotation]
	// Invert the edit sequence so pixels outside the selected rectangle never
	// enter the OCR image, even at a nonzero deskew angle.
	for y := top; y < bottom; y++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for x := left; x < right; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			px := int(math.Round(cx + cos*dx + sin*dy))
			py := int(math.Round(cy - sin*dx + cos*dy))
			pixel := color.Gray{Y: 255}
			if px >= left && px < right && py >= top && py < bottom {
				px, py = OriginalPixel(px, py, ow, oh, turn)
				px, py = OriginalPixel(px, py, w, h, orientation)
				pixel = gray.GrayAt(px, py)
			}
			result.SetGray(x-left, y-top, pixel)
		}
	}
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err = encoder.Encode(&buf, result); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Retry faded documents on a disposable copy. A percentile stretch keeps
// a narrow range of gray print legible without letting a few dust pixels
// dictate the black point. Never write the processed copy to uploads.
func BoostReceipt(ctx context.Context, data []byte) []byte {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	bounds := src.Bounds()
	gray := image.NewGray(bounds)
	draw.Draw(gray, bounds, image.White, image.Point{}, draw.Src)
	draw.Draw(gray, bounds, src, bounds.Min, draw.Over)
	var bins [256]int
	for _, p := range gray.Pix {
		bins[int(p)]++
	}
	low, high := 0, 255
	for total := 0; low < 254 && total+bins[low] < len(gray.Pix)/100; low++ {
		total += bins[low]
	}
	for total := 0; high > 0 && total+bins[high] < len(gray.Pix)/100; high-- {
		total += bins[high]
	}
	if high-low < 8 {
		return data
	}
	var table [256]byte
	for i := range table {
		table[i] = byte(min(255, max(0, 255*(i-low)/(high-low))))
	}
	for i, p := range gray.Pix {
		if i%65536 == 0 && ctx.Err() != nil {
			return data
		}
		gray.Pix[i] = table[p]
	}
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if encoder.Encode(&buf, gray) != nil {
		return data
	}
	return buf.Bytes()
}

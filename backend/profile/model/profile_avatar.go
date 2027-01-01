package model

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"lifeos/backend/internal/platform"
	"strings"
)

const avatarLimit = 2 << 20

func ProfileAvatar(encoded string) ([]byte, error) {
	invalid := platform.Bad("Upload a JPEG or PNG up to 2 MiB and 12 megapixels, no more than 4096 pixels on either edge")
	if encoded == "" || len(encoded) > base64.StdEncoding.EncodedLen(avatarLimit) || strings.ContainsAny(encoded, "\r\n") {
		return nil, invalid
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) > avatarLimit {
		return nil, invalid
	}
	config, kind, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (kind != "jpeg" && kind != "png") || config.Width <= 0 || config.Width > 4096 || config.Height <= 0 || config.Height > 4096 || config.Width*config.Height > 12_000_000 {
		return nil, invalid
	}
	source, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil || format != kind || source.Bounds().Dx() != config.Width || source.Bounds().Dy() != config.Height {
		return nil, invalid
	}

	// Center-crop and average the covered pixels onto white. Re-encoding only
	// the image pixels drops EXIF location, embedded previews and extra data.
	side := min(config.Width, config.Height)
	size := min(side, 512)
	left := source.Bounds().Min.X + (config.Width-side)/2
	top := source.Bounds().Min.Y + (config.Height-side)/2
	avatar := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		y0, y1 := top+y*side/size, top+(y+1)*side/size
		for x := 0; x < size; x++ {
			x0, x1 := left+x*side/size, left+(x+1)*side/size
			var red, green, blue uint32
			for row := y0; row < y1; row++ {
				for col := x0; col < x1; col++ {
					r, g, b, a := source.At(col, row).RGBA()
					red += r + 65535 - a
					green += g + 65535 - a
					blue += b + 65535 - a
				}
			}
			divisor := uint32((y1 - y0) * (x1 - x0) * 257)
			avatar.SetRGBA(x, y, color.RGBA{R: uint8(red / divisor), G: uint8(green / divisor), B: uint8(blue / divisor), A: 255})
		}
	}
	var result bytes.Buffer
	if err = jpeg.Encode(&result, avatar, &jpeg.Options{Quality: 88}); err != nil {
		return nil, invalid
	}
	return result.Bytes(), nil
}

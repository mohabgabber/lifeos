package model

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/jpeg"
	"lifeos/backend/internal/platform"
)

// One private, bounded image per calendar day. The log only holds a flag
// so reading XP, other dates or a household goal never fetches the image.
func MomentAttachment(a platform.AppRequest, in LifeInput) (string, error) {
	if a.App != "daily" {
		return "", platform.Forbidden
	}
	item, e := a.Personal("moment-picture", in.Day)
	if e != nil {
		return "", e
	}
	if in.Action == "memory" {
		if in.Attachment != "" {
			image, e := MomentJPEG(in.Attachment)
			if e != nil {
				return "", e
			}
			if _, e = a.Save(item, image); e != nil {
				return "", e
			}
			return image, nil
		}
		if in.RemoveAttachment {
			if item.Version > 0 {
				return "", a.Erase(item.ID, item.Version)
			}
			return "", nil
		}
	}
	if item.Version == 0 {
		return "", nil
	}
	var raw string
	e = json.Unmarshal(item.Data, &raw)
	return raw, e
}

func MomentJPEG(input string) (string, error) {
	invalid := platform.Bad("Choose a smaller JPEG for this memory")
	if len(input) > 1500000 {
		return "", invalid
	}
	raw, e := base64.StdEncoding.DecodeString(input)
	if e != nil {
		return "", invalid
	}
	cfg, e := jpeg.DecodeConfig(bytes.NewReader(raw))
	if e != nil || cfg.Width > 1440 || cfg.Height > 1440 {
		return "", invalid
	}
	img, e := jpeg.Decode(bytes.NewReader(raw))
	if e != nil {
		return "", invalid
	}
	// Re-encode for safety and remove EXIF/GPS even with a nonstandard client.
	var b bytes.Buffer
	if e = jpeg.Encode(&b, ResizeMeal(img, 960), &jpeg.Options{Quality: 84}); e != nil {
		return "", invalid
	}
	if b.Len() > 750000 {
		b.Reset()
		if e = jpeg.Encode(&b, ResizeMeal(img, 768), &jpeg.Options{Quality: 74}); e != nil || b.Len() > 750000 {
			return "", invalid
		}
	}
	return base64.StdEncoding.EncodeToString(b.Bytes()), nil
}

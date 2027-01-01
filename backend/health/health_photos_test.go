package health

import (
	"bytes"
	"image"
	"image/jpeg"
	healthmodel "lifeos/backend/health/model"
	"testing"
)

func TestProgressOrientation(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 800, 600))
	out, err := healthmodel.ProgressJPEG(src, 6, 320)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil || cfg.Width != 240 || cfg.Height != 320 {
		t.Fatal(cfg, err)
	}
}

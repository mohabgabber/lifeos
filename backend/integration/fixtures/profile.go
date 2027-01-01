package fixtures

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"testing"
)

func ProfilePicture(t *testing.T, width, height int) string {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	data.WriteString("extra metadata")
	return base64.StdEncoding.EncodeToString(data.Bytes())
}

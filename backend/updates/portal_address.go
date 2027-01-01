package updates

import (
	"bytes"
	"encoding/base64"
	"github.com/skip2/go-qrcode"
	"html"
	"net/url"
)

// Use the operator's origin, never request headers, account IDs or login tokens.
func WithServerAddress(page []byte, origin string) []byte {
	u, err := url.Parse(origin)
	if err != nil || len(origin) > 512 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || u.Opaque != "" {
		return page
	}
	png, err := qrcode.Encode(origin, qrcode.Medium, 384)
	if err != nil {
		return page
	}
	panel := `<details><summary>Connect your phone</summary>
 <p>Open LifeOS on Android and choose Scan a server QR code. Confirm the address, then sign in on your phone.</p>
 <img alt="QR code for this server" width="192" height="192" style="display:block;margin:16px auto;border-radius:12px;max-width:100%;height:auto" src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(png) + `">
 <p style="text-align:center;overflow-wrap:anywhere"><code>` + html.EscapeString(origin) + `</code></p>
 <p>This code contains only the server address.</p></details>`
	return bytes.Replace(page, []byte("<!-- server-address -->"), []byte(panel), 1)
}

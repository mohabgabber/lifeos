package identity

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	identitymodel "lifeos/backend/identity/model"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
)

func TestPasskeySigningOrigin(t *testing.T) {
	t.Setenv("LIFEOS_OFFICIAL_ORIGIN", "https://life.example.org")
	s := platform.Server{Origin: "https://example.test", Secure: true}
	r := httptest.NewRequest("GET", identitymodel.PasskeyPath, nil)
	r.Header.Set("X-Client", "android")
	t.Setenv("LIFEOS_ANDROID_PASSKEY_ORIGIN", "")
	if identitymodel.PasskeyProvider(&s, r).Web != nil {
		t.Fatal("accepted unconfigured native application")
	}
	cert := sha256.Sum256([]byte("synthetic signing certificate"))
	origin := identitymodel.AndroidSigningPrefix + base64.RawURLEncoding.EncodeToString(cert[:])
	t.Setenv("LIFEOS_ANDROID_PASSKEY_ORIGIN", origin)
	if rp := identitymodel.PasskeyProvider(&s, r); rp.Web == nil || rp.Origin != origin {
		t.Fatal(rp.Reason)
	}
	s.Origin = "https://life.example.org"
	if rp := identitymodel.PasskeyProvider(&s, r); rp.Web == nil || rp.Origin == origin {
		t.Fatal("the production pin was replaced")
	}
	links, err := identitymodel.PasskeyAssetLinks(&s, nil, r)
	data, _ := json.Marshal(links)
	if err != nil || !bytes.Contains(data, []byte("co.gabber.expenseledger")) || !bytes.Contains(data, []byte("FC:89:71:AB")) {
		t.Fatal(err)
	}
	s.Origin = "http://example.test"
	s.Secure = false
	if identitymodel.PasskeyProvider(&s, r).Web != nil {
		t.Fatal("accepted native sign in over HTTP")
	}
}

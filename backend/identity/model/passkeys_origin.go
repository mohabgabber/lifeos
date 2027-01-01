package model

import (
	"encoding/base64"
	"encoding/hex"
	"github.com/go-webauthn/webauthn/protocol"
	wa "github.com/go-webauthn/webauthn/webauthn"
	"lifeos/backend/internal/platform"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const AndroidSigningPrefix = "android:apk-key-hash:"

// Matches the release certificate required by deployment/ci/sign_android.sh. An operator
// deploying to a different domain must authorize that site's signing app.
func OfficialAndroidSite(s *platform.Server) bool {
	return s.Secure && s.Origin != "" && s.Origin == os.Getenv("LIFEOS_OFFICIAL_ORIGIN")
}

const lifeOSAndroidSigningCert = "fc8971ab2921e89ca2b78d02f38391c68218a9512ff23d9688182787783b7b2c"

// Only the certificate digest names the signing identity. An APK download
// digest changes on every build and is never an application identity.
func androidSigningIdentity(s *platform.Server) (origin, fingerprint string) {
	var cert []byte
	var err error
	if OfficialAndroidSite(s) {
		cert, err = hex.DecodeString(lifeOSAndroidSigningCert)
		if err != nil {
			return "", ""
		}
	} else {
		configured := os.Getenv("LIFEOS_ANDROID_PASSKEY_ORIGIN")
		encoded, valid := strings.CutPrefix(configured, AndroidSigningPrefix)
		if !valid {
			return "", ""
		}
		cert, err = base64.RawURLEncoding.Strict().DecodeString(encoded)
		if err != nil || base64.RawURLEncoding.EncodeToString(cert) != encoded {
			return "", ""
		}
	}
	if len(cert) != 32 {
		return "", ""
	}
	parts := make([]string, len(cert))
	for i := range cert {
		parts[i] = strings.ToUpper(hex.EncodeToString(cert[i : i+1]))
	}
	return AndroidSigningPrefix + base64.RawURLEncoding.EncodeToString(cert), strings.Join(parts, ":")
}

func PasskeyAssetLinks(s *platform.Server, _ http.ResponseWriter, _ *http.Request) (any, error) {
	links := []any{}
	if !s.Secure {
		return links, nil
	}
	_, fingerprint := androidSigningIdentity(s)
	if fingerprint != "" {
		relations := []string{"delegate_permission/common.get_login_creds"}
		// Bitwarden Android checks handle_all_urls even for a native passkey
		// assertion. Only the pinned release on our own site gets this grant.
		// This does not register any URL intent filters in the app.
		if OfficialAndroidSite(s) {
			relations = append(relations, "delegate_permission/common.handle_all_urls")
		}
		links = append(links, map[string]any{
			"relation": relations,
			"target":   map[string]any{"namespace": "android_app", "package_name": "co.gabber.expenseledger", "sha256_cert_fingerprints": []string{fingerprint}},
		})
	}
	return links, nil
}

type passkeyRP struct {
	Web                *wa.WebAuthn `json:"-"`
	id, Origin, Reason string       `json:"-"`
}

func PasskeyProvider(s *platform.Server, r *http.Request) passkeyRP {
	disabled := passkeyRP{Reason: "Configure a trusted HTTPS site to use passkeys."}
	u, err := url.Parse(s.Origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || net.ParseIP(u.Hostname()) != nil {
		return disabled
	}
	if !(s.Secure && u.Scheme == "https") && !(u.Scheme == "http" && u.Hostname() == "localhost") {
		return disabled
	}
	rp := passkeyRP{id: strings.ToLower(u.Hostname()), Origin: s.Origin}
	timeout := wa.TimeoutConfig{Enforce: true, Timeout: 2 * time.Minute, TimeoutUVD: 2 * time.Minute}
	resident := true
	config := &wa.Config{
		RPID: rp.id, RPDisplayName: "LifeOS", RPOrigins: []string{s.Origin},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{RequireResidentKey: &resident,
			ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationRequired},
		Timeouts: wa.TimeoutsConfig{Login: timeout, Registration: timeout},
	}
	if r.Header.Get("X-Client") == "android" {
		app, _ := androidSigningIdentity(s)
		if !s.Secure || app == "" {
			return passkeyRP{Reason: "Android passkeys require an authorized release signing certificate and HTTPS."}
		}
		config.RPOpaqueOrigins = []string{app}
		rp.Origin = app
	}
	rp.Web, err = wa.New(config)
	if err != nil {
		return disabled
	}
	return rp
}

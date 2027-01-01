package main

import (
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	wa "github.com/go-webauthn/webauthn/webauthn"
)

const androidSigningPrefix = "android:apk-key-hash:"

// Matches the release certificate required by ci/android.sh. An operator
// deploying to a different domain must authorize that site's signing app.
func (s *server) officialAndroidSite() bool {
	return s.secure && s.origin != "" && s.origin == os.Getenv("LIFEOS_OFFICIAL_ORIGIN")
}

const lifeOSAndroidSigningCert = "fc8971ab2921e89ca2b78d02f38391c68218a9512ff23d9688182787783b7b2c"

// Only the certificate digest names the signing identity. An APK download
// digest changes on every build and is never an application identity.
func (s *server) androidSigningIdentity() (origin, fingerprint string) {
	var cert []byte
	var err error
	if s.officialAndroidSite() {
		cert, err = hex.DecodeString(lifeOSAndroidSigningCert)
		if err != nil {
			return "", ""
		}
	} else {
		configured := os.Getenv("LIFEOS_ANDROID_PASSKEY_ORIGIN")
		encoded, valid := strings.CutPrefix(configured, androidSigningPrefix)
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
	return androidSigningPrefix + base64.RawURLEncoding.EncodeToString(cert), strings.Join(parts, ":")
}

func (s *server) passkeyAssetLinks(_ http.ResponseWriter, _ *http.Request) (any, error) {
	links := []any{}
	if !s.secure {
		return links, nil
	}
	_, fingerprint := s.androidSigningIdentity()
	if fingerprint != "" {
		relations := []string{"delegate_permission/common.get_login_creds"}
		// Bitwarden Android checks handle_all_urls even for a native passkey
		// assertion. Only the pinned release on our own site gets this grant.
		// This does not register any URL intent filters in the app.
		if s.officialAndroidSite() {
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
	web                *wa.WebAuthn
	id, origin, reason string
}

func (s *server) passkeyProvider(r *http.Request) passkeyRP {
	disabled := passkeyRP{reason: "Configure a trusted HTTPS site to use passkeys."}
	u, err := url.Parse(s.origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || net.ParseIP(u.Hostname()) != nil {
		return disabled
	}
	if !(s.secure && u.Scheme == "https") && !(u.Scheme == "http" && u.Hostname() == "localhost") {
		return disabled
	}
	rp := passkeyRP{id: strings.ToLower(u.Hostname()), origin: s.origin}
	timeout := wa.TimeoutConfig{Enforce: true, Timeout: 2 * time.Minute, TimeoutUVD: 2 * time.Minute}
	resident := true
	config := &wa.Config{
		RPID: rp.id, RPDisplayName: "LifeOS", RPOrigins: []string{s.origin},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{RequireResidentKey: &resident,
			ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationRequired},
		Timeouts: wa.TimeoutsConfig{Login: timeout, Registration: timeout},
	}
	if r.Header.Get("X-Client") == "android" {
		app, _ := s.androidSigningIdentity()
		if !s.secure || app == "" {
			return passkeyRP{reason: "Android passkeys require an authorized release signing certificate and HTTPS."}
		}
		config.RPOpaqueOrigins = []string{app}
		rp.origin = app
	}
	rp.web, err = wa.New(config)
	if err != nil {
		return disabled
	}
	return rp
}

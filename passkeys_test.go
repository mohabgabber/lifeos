package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

func TestPasskeyDigitalAssetLinks(t *testing.T) {
	t.Setenv("LIFEOS_OFFICIAL_ORIGIN", "https://life.example.org")
	const login = "delegate_permission/common.get_login_creds"
	const urls = "delegate_permission/common.handle_all_urls"
	const cert = "FC:89:71:AB:29:21:E8:9C:A2:B7:8D:02:F3:83:91:C6:82:18:A9:51:2F:F2:3D:96:88:18:27:87:78:3B:7B:2C"
	for _, tc := range []struct {
		name, site, setting string
		secure              bool
		relations           []string
	}{
		{"production", "https://life.example.org", "", true, []string{login, urls}},
		{"insecure", "https://life.example.org", "", false, nil},
		{"unconfigured", "https://other.test", "", true, nil},
		{"other site", "https://other.test", androidSigningPrefix + base64.RawURLEncoding.EncodeToString(make([]byte, 32)), true, []string{login}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFEOS_ANDROID_PASSKEY_ORIGIN", tc.setting)
			s := server{origin: tc.site, secure: tc.secure}
			req := httptest.NewRequest(http.MethodGet, tc.site+"/.well-known/assetlinks.json", nil)
			req.Header.Set("User-Agent", "Googlebot")
			w := httptest.NewRecorder()
			s.handler().ServeHTTP(w, req)
			if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") || !strings.Contains(w.Header().Get("X-Robots-Tag"), "noindex") {
				t.Fatalf("invalid public association response %d", w.Code)
			}
			var links []struct {
				Relation []string
				Target   struct {
					Namespace string
					Package   string   `json:"package_name"`
					Certs     []string `json:"sha256_cert_fingerprints"`
				}
			}
			if err := json.Unmarshal(w.Body.Bytes(), &links); err != nil {
				t.Fatal(err)
			}
			if len(tc.relations) == 0 {
				if len(links) != 0 {
					t.Fatal("untrusted association")
				}
				return
			}
			if len(links) != 1 || !slices.Equal(links[0].Relation, tc.relations) {
				t.Fatal("wrong credential provider relations", links)
			}
			app := links[0].Target
			if app.Namespace != "android_app" || app.Package != "co.gabber.expenseledger" || len(app.Certs) != 1 || tc.name == "production" && app.Certs[0] != cert {
				t.Fatal("wrong signing identity")
			}
		})
	}
}

func TestPasskeySigningOrigin(t *testing.T) {
	t.Setenv("LIFEOS_OFFICIAL_ORIGIN", "https://life.example.org")
	s := server{origin: "https://example.test", secure: true}
	r := httptest.NewRequest("GET", passkeyPath, nil)
	r.Header.Set("X-Client", "android")
	t.Setenv("LIFEOS_ANDROID_PASSKEY_ORIGIN", "")
	if s.passkeyProvider(r).web != nil {
		t.Fatal("accepted unconfigured native application")
	}
	cert := sha256.Sum256([]byte("synthetic signing certificate"))
	origin := androidSigningPrefix + base64.RawURLEncoding.EncodeToString(cert[:])
	t.Setenv("LIFEOS_ANDROID_PASSKEY_ORIGIN", origin)
	if rp := s.passkeyProvider(r); rp.web == nil || rp.origin != origin {
		t.Fatal(rp.reason)
	}
	s.origin = "https://life.example.org"
	if rp := s.passkeyProvider(r); rp.web == nil || rp.origin == origin {
		t.Fatal("the production pin was replaced")
	}
	links, err := s.passkeyAssetLinks(nil, r)
	data, _ := json.Marshal(links)
	if err != nil || !bytes.Contains(data, []byte("co.gabber.expenseledger")) || !bytes.Contains(data, []byte("FC:89:71:AB")) {
		t.Fatal(err)
	}
	s.origin = "http://example.test"
	s.secure = false
	if s.passkeyProvider(r).web != nil {
		t.Fatal("accepted native sign in over HTTP")
	}
}

// Each test generates a fresh synthetic device key. The private part lives
// only in this fixture; the API receives standard creation and assertion JSON.
type syntheticPasskey struct {
	unverified         bool
	key                *ecdsa.PrivateKey
	handle, origin, rp string
	rawID              []byte
}

func (k syntheticPasskey) credential(t *testing.T, challenge string, create bool, counter uint32) map[string]any {
	t.Helper()
	encode := base64.RawURLEncoding.EncodeToString
	mode := "webauthn.get"
	flags := byte(0x05)
	if k.unverified {
		flags = 1
	}
	if create {
		mode = "webauthn.create"
		flags |= 0x40
	}
	raw, _ := json.Marshal(map[string]string{"type": mode, "origin": k.origin, "challenge": challenge})
	rpHash := sha256.Sum256([]byte(k.rp))
	auth := binary.BigEndian.AppendUint32(append(rpHash[:], flags), counter)
	response := map[string]string{"clientDataJSON": encode(raw)}
	if create {
		public, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: k.key.X.FillBytes(make([]byte, 32)), -3: k.key.Y.FillBytes(make([]byte, 32))})
		if err != nil {
			t.Fatal(err)
		}
		auth = append(auth, make([]byte, 16)...)
		auth = binary.BigEndian.AppendUint16(auth, uint16(len(k.rawID)))
		auth = append(auth, k.rawID...)
		auth = append(auth, public...)
		attestation, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "authData": auth, "attStmt": map[string]any{}})
		if err != nil {
			t.Fatal(err)
		}
		response["attestationObject"] = encode(attestation)
	} else {
		client := sha256.Sum256(raw)
		signed := sha256.Sum256(append(auth, client[:]...))
		signature, err := ecdsa.SignASN1(rand.Reader, k.key, signed[:])
		if err != nil {
			t.Fatal(err)
		}
		response["signature"] = encode(signature)
		response["authenticatorData"] = encode(auth)
		response["userHandle"] = k.handle
	}
	return map[string]any{"rawId": encode(k.rawID), "id": encode(k.rawID), "type": "public-key", "response": response, "clientExtensionResults": map[string]any{}}
}

func TestPasskeyAccountLifecycle(t *testing.T) {
	db := financeTestDatabase(t)
	s := server{origin: "https://ledger.example.test", secure: true, zone: time.UTC, db: db, passwordSlots: make(chan struct{}, 1)}
	api := s.handler()
	const secret = "example-test-password"
	if _, err := db.Exec("UPDATE members SET hash=$1 WHERE id='one'", s.hash(secret, randomID())); err != nil {
		t.Fatal(err)
	}
	call := func(action, user string, body any, want int) map[string]any {
		t.Helper()
		data, _ := json.Marshal(body)
		method := "POST"
		if body == nil {
			method = "GET"
		}
		r := httptest.NewRequest(method, passkeyPath+action, bytes.NewReader(data))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Origin", s.origin)
		if user != "" {
			r.Header.Set("Authorization", "Bearer "+user)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s wanted HTTP %d received %d %s", action, want, w.Code, w.Body)
		}
		var result map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result["needsCode"] == true && w.Header().Get("Set-Cookie") != "" {
			t.Fatal("session issued without second factor")
		}
		if result["ok"] == true && (result["token"] != nil || w.Header().Get("Set-Cookie") == "") {
			t.Fatal("expected browser cookie")
		}
		return result
	}
	call("", "", nil, 401)
	call("/register/start", "one", map[string]string{"name": "Device"}, 400)
	begin := call("/register/start", "one", map[string]string{"name": "Device", "currentPassword": secret}, 200)
	options := begin["publicKey"].(map[string]any)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	device := syntheticPasskey{key: key, rawID: []byte(randomID()), handle: options["user"].(map[string]any)["id"].(string), origin: s.origin, rp: "ledger.example.test"}
	register := map[string]any{"requestId": begin["requestId"], "credential": device.credential(t, options["challenge"].(string), true, 0)}
	call("/register/finish", "two", register, 401)
	list := call("/register/finish", "one", register, 200)
	call("/register/finish", "one", register, 401)
	id := list["passkeys"].([]any)[0].(map[string]any)["id"]
	login := func(counter uint32) map[string]any {
		start := call("/login/start", "", map[string]string{}, 200)
		opts := start["publicKey"].(map[string]any)
		if opts["userVerification"] != "required" {
			t.Fatal("user verification missing")
		}
		return map[string]any{"requestId": start["requestId"], "credential": device.credential(t, opts["challenge"].(string), false, counter)}
	}
	expired := login(1)
	if _, err = db.Exec("UPDATE lifeos_passkey_challenge SET expires=now()-interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	call("/login/finish", "", expired, 401)
	device.origin = "https://different.example.test"
	call("/login/finish", "", login(1), 401)
	device.origin = s.origin
	assertion := login(1)
	call("/login/finish", "", assertion, 200)
	call("/login/finish", "", assertion, 401)
	if _, err = db.Exec("INSERT INTO lifeos_authenticator(member,encrypted,active) VALUES('one','synthetic',true)"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO lifeos_recovery(member,hash) VALUES('one',$1)", digest("one\x00TESTRECOVERY")); err != nil {
		t.Fatal(err)
	}
	device.unverified = true
	call("/login/finish", "", login(2), 401)
	device.unverified = false
	verified := login(2)
	second := call("/login/finish", "", verified, 200)
	if second["ok"] != true || second["needsCode"] != nil || second["requestId"] != nil {
		t.Fatal("user-verified passkey requested another factor")
	}
	call("/login/finish", "", verified, 401)
	var remaining int
	if err = db.QueryRow("SELECT count(*) FROM lifeos_recovery WHERE member='one'").Scan(&remaining); err != nil || remaining != 1 {
		t.Fatal("passkey consumed a recovery code", err)
	}
	if _, err = db.Exec("DELETE FROM lifeos_authenticator WHERE member='one'"); err != nil {
		t.Fatal(err)
	}
	call("/remove", "one", map[string]any{"id": id, "currentPassword": secret}, 200)
	call("/login/finish", "", login(3), 401)
}

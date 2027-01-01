package shield

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"lifeos/backend"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"lifeos/backend/internal/shield"
	shieldpkg "lifeos/backend/shield"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestShieldScopeAndRevocation(t *testing.T) {
	pub := func() string {
		priv, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes())
	}
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	t.Setenv("LIFEOS_SHIELD_ENDPOINT", "vpn.example.test:51820")
	gateway := pub()
	t.Setenv("LIFEOS_SHIELD_PUBLIC_KEY", gateway)
	t.Setenv("LIFEOS_SHIELD_LINK", "yes")
	oldStatus, oldControl := shieldpkg.ShieldStatus, shieldpkg.ShieldControl
	defer func() { shieldpkg.ShieldStatus, shieldpkg.ShieldControl = oldStatus, oldControl }()
	dir := t.TempDir()
	shieldpkg.ShieldStatus, shieldpkg.ShieldControl = filepath.Join(dir, "status"), filepath.Join(dir, "control")
	status, _ := json.Marshal(shield.Report{Timestamp: time.Now().Unix(), Gateway: gateway, Resolver: true, Filter: true, IPv4: true, IPv6: true})
	if err := os.WriteFile(shieldpkg.ShieldStatus, status, 0600); err != nil {
		t.Fatal(err)
	}
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	call := integrationfixtures.SettingsClient(t, &s)
	ctx := context.Background()
	peers := func() []shield.Peer {
		if err := shieldpkg.WritePeers(&s, ctx); err != nil {
			t.Fatal(err)
		}
		var c shield.Config
		b, e := os.ReadFile(shieldpkg.ShieldControl)
		if e != nil || json.Unmarshal(b, &c) != nil || c.Gateway != gateway {
			t.Fatal("invalid peer export", e)
		}
		return c.Peers
	}
	call("two", "v1/shield/source", platform.Fields{"id": "light", "enabled": false}, 403)
	t.Run("native household membership is independent of Shield", func(t *testing.T) {
		key := pub()
		body := platform.Fields{"name": "PC", "public": key, "key": pub()}
		call("two", "v1/mesh/network", body, 400)
		data, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/api/v1/mesh/network", bytes.NewReader(data))
		r.Header.Set("X-Client", "windows")
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer two")
		w := httptest.NewRecorder()
		backend.Handler(&s).ServeHTTP(w, r)
		var device platform.Fields
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &device) != nil || device["linkToken"] == nil {
			t.Fatalf("native enrollment failed (%d)", w.Code)
		}
		id := device["id"].(string)
		if ps := peers(); len(ps) != 1 || !ps[0].MeshOnly || ps[0].Key != key || ps[0].LinkHash != platform.Digest(device["linkToken"].(string)) {
			t.Fatal("incorrect household gateway identity")
		}
		if len(call("two", "v1/shield/status", platform.Fields{}, 200)["devices"].([]any)) > 0 {
			t.Fatal("Mesh device appeared in Shield")
		}
		call("one", "v1/mesh/depart", platform.Fields{"peer": id}, 400)
		call("two", "v1/mesh/depart", platform.Fields{"peer": id}, 200)
		if len(peers()) > 0 {
			t.Fatal("departed device retained gateway access")
		}
	})
	call("one", "v1/shield/source", platform.Fields{"id": "https://example.invalid", "enabled": true}, 400)
	if call("one", "v1/shield/source", platform.Fields{"id": "pro.mini", "enabled": false}, 200)["disabled"] != float64(4) {
		t.Fatal("source switch")
	}
	call("one", "v1/shield/source", platform.Fields{"id": "pro.mini", "enabled": true}, 200)
	ticket := call("one", "v1/shield/invite", platform.Fields{}, 200)["token"]
	call("two", "v1/shield/enroll", platform.Fields{"key": pub(), "name": "phone", "token": ticket}, 403)
	owner := call("one", "v1/shield/enroll", platform.Fields{"key": pub(), "name": "owner", "token": ticket}, 200)["id"].(string)
	call("one", "v1/shield/enroll", platform.Fields{"key": pub(), "name": "another", "token": ticket}, 403)
	expired := call("one", "v1/shield/invite", platform.Fields{}, 200)["token"]
	if _, e := db.Exec("UPDATE shield_invite SET expires=now()-interval '1 minute'"); e != nil {
		t.Fatal(e)
	}
	call("one", "v1/shield/enroll", platform.Fields{"key": pub(), "name": "another", "token": expired}, 403)
	phone := call("two", "v1/shield/enroll", platform.Fields{"key": pub(), "name": "test"}, 200)["id"].(string)
	call("two", "v1/shield/rule", platform.Fields{"id": owner, "domain": "private.example"}, 403)
	call("two", "v1/shield/rule", platform.Fields{"id": "household", "domain": "private.example"}, 403)
	call("two", "v1/shield/rule", platform.Fields{"id": phone, "domain": "*.private.example", "allow": true, "hours": 2}, 200)
	call("one", "v1/shield/rule", platform.Fields{"id": "household", "domain": "global.example"}, 200)
	call("two", "v1/shield/profile", platform.Fields{"id": phone, "profile": "Custom", "modules": 6}, 200)
	key := pub()
	newToken := call("two", "v1/shield/rotate", platform.Fields{"id": phone, "key": key}, 200)["linkToken"].(string)
	ps := peers()
	if len(ps) != 2 {
		t.Fatal("missing devices")
	}
	for _, p := range ps {
		if p.ID == phone && (p.LinkHash != platform.Digest(newToken) || p.Key != key || len(p.Rules) != 2 || p.Modules != 6 || p.Rules[0].Domain != "global.example") {
			t.Fatal("bad device rules or credentials")
		}
		if p.ID == owner && len(p.Rules) != 1 {
			t.Fatal("rule leaked")
		}
	}
	if e := shieldpkg.StoreShieldUsage(&s, ctx, phone, shield.Traffic{Sent: 2000, Received: 1000, Queries: 127, Blocked: 45, Threats: 12}, shield.Traffic{Sent: 20}); e != nil {
		t.Fatal(e)
	}
	if e := shieldpkg.StoreShieldUsage(&s, ctx, phone, shield.Traffic{Sent: 100}, shield.Traffic{Sent: 2000}); e != nil {
		t.Fatal(e)
	}
	v := call("two", "v1/shield/status", platform.Fields{}, 200)
	if len(v["devices"].([]any)) != 1 || len(v["series"].([]any)) != 1 || v["series"].([]any)[0].([]any)[1] != float64(2080) {
		t.Fatal("usage counters")
	}
	v = call("one", "v1/shield/status", platform.Fields{"id": phone}, 200)
	if len(v["series"].([]any)) != 0 || len(v["rules"].([]any)) != 1 {
		t.Fatal("owner received member history")
	}
	call("two", "v1/shield/summary", platform.Fields{"days": 1}, 200)
	if _, e := db.Exec("UPDATE shield_retention SET next_summary=now()"); e != nil {
		t.Fatal(e)
	}
	if e := shieldpkg.SendShieldSummaries(&s, ctx); e != nil {
		t.Fatal(e)
	}
	if e := shieldpkg.SendShieldSummaries(&s, ctx); e != nil {
		t.Fatal(e)
	}
	var notices int
	if e := db.QueryRow("SELECT count(*) FROM lifeos_notice WHERE event='shield-summary' AND member='two'").Scan(&notices); e != nil || notices != 1 {
		t.Fatal("duplicates or missing summary", e)
	}
	call("two", "v1/shield/retention", platform.Fields{"days": 0}, 200)
	if e := shieldpkg.StoreShieldUsage(&s, ctx, phone, shield.Traffic{Sent: 500}, shield.Traffic{}); e != nil {
		t.Fatal(e)
	}
	result := call("two", "v1/shield/status", platform.Fields{}, 200)
	if len(result["series"].([]any)) != 0 || len(result["events"].([]any)) != 0 {
		t.Fatal("retention")
	}
	if _, e := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('two','shield','test')"); e != nil {
		t.Fatal(e)
	}
	call("two", "v1/shield/status", platform.Fields{}, 423)
	call("one", "v1/shield/revoke", platform.Fields{"id": phone}, 200)
	if p := peers(); len(p) != 1 || p[0].ID != owner {
		t.Fatal("unexpected device revoked")
	}
}

func TestShieldTorAvailabilityAndRecovery(t *testing.T) {
	// Exercise the control plane with local reports only. Never change routing.
	key := func() string {
		priv, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes())
	}
	gateway := key()
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	t.Setenv("LIFEOS_SHIELD_ENDPOINT", "vpn.example.test:51820")
	t.Setenv("LIFEOS_SHIELD_PUBLIC_KEY", gateway)
	oldStatus, oldControl := shieldpkg.ShieldStatus, shieldpkg.ShieldControl
	defer func() { shieldpkg.ShieldStatus, shieldpkg.ShieldControl = oldStatus, oldControl }()
	dir := t.TempDir()
	shieldpkg.ShieldStatus, shieldpkg.ShieldControl = filepath.Join(dir, "status"), filepath.Join(dir, "control")
	s := platform.Server{Db: integrationfixtures.FinanceTestDatabase(t), Zone: time.UTC}
	call := integrationfixtures.SettingsClient(t, &s)
	report := func(listener bool, age int64, host string) {
		data, err := json.Marshal(shield.Report{Timestamp: time.Now().Unix() - age, Gateway: host, TorListener: listener, Resolver: true, Filter: true, IPv4: true, IPv6: true})
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(shieldpkg.ShieldStatus, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	report(false, 0, gateway)
	id := call("two", "v1/shield/enroll", platform.Fields{"key": key(), "name": "Phone"}, 200)["id"].(string)
	set := func(enabled bool, status int) {
		call("two", "v1/shield/profile", platform.Fields{"id": id, "profile": "Balanced", "torTCP": enabled}, status)
	}
	verify := func(listener, requested bool) {
		v := call("two", "v1/shield/status", platform.Fields{}, 200)
		d := v["devices"].([]any)[0].(map[string]any)
		if d["torListener"] != listener || d["torTCP"] != requested {
			t.Fatalf("expected listener=%t requested=%t", listener, requested)
		}
	}
	published := func(expected bool) {
		t.Helper()
		d := call("two", "v1/shield/status", platform.Fields{}, 200)["devices"].([]any)[0].(map[string]any)
		if d["routePublished"] != expected {
			t.Fatalf("route published, expected %t", expected)
		}
	}
	call("two", "v1/shield/enroll", platform.Fields{"key": key(), "name": "Tablet", "torTCP": true}, 400)
	published(false)
	set(true, 400)
	verify(false, false)
	report(true, 60, gateway)
	set(true, 400)
	report(true, 0, key())
	set(true, 400)
	report(true, 0, gateway)
	set(true, 200)
	verify(true, true)
	report(false, 0, gateway)
	verify(false, true)
	set(true, 400)
	if err := shieldpkg.WritePeers(&s, context.Background()); err != nil {
		t.Fatal(err)
	}
	published(true)
	data, err := os.ReadFile(shieldpkg.ShieldControl)
	var cfg shield.Config
	if err != nil || json.Unmarshal(data, &cfg) != nil || len(cfg.Peers) != 1 || !cfg.Peers[0].TorTCP {
		t.Fatal("listener failure must not silently drop a peer's Tor policy")
	}
	report(true, 60, gateway)
	set(false, 200)
	published(false)
	if err := shieldpkg.WritePeers(&s, context.Background()); err != nil {
		t.Fatal(err)
	}
	published(true)
	verify(false, false)
	report(true, 0, gateway)
	call("one", "v1/shield/profile", platform.Fields{"id": id, "profile": "Balanced", "managed": true}, 200)
	set(true, 403)
	verify(true, false)
}

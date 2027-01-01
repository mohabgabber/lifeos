package main

import (
	"lifeos/backend/internal/shield"
	"testing"
	"time"
)

func TestShieldAutomaticFailover(t *testing.T) {
	for _, rcode := range []byte{0, 2, 3, 5} {
		calls := 0
		_, _ = automatic(nil, false, func(_ []byte, _ bool, src string) ([]byte, error) {
			calls++
			if calls == 2 && src != "127.0.0.3" {
				t.Fatal("wrong fallback")
			}
			b := make([]byte, 12)
			b[3] = 0x80 | rcode
			return b, nil
		})
		if (calls == 2) != (rcode == 2 || rcode == 5) {
			t.Fatalf("rcode %d attempted %d providers", rcode, calls)
		}
	}
}

func TestShieldEphemeralDiagnostics(t *testing.T) {
	p := shield.Peer{Key: "device"}
	defer pruneDiagnostics(nil)
	start := shield.Lookup{Trace: "start", Scope: "current"}
	req := shield.Lookup{Trace: "read", Scope: start.Scope}
	if until := traceRequest(start, p).Until; until <= time.Now().Unix() || until > time.Now().Unix()+300 {
		t.Fatal("invalid window")
	}
	for i := 0; i < 55; i++ {
		observe(p, "test.example", "answer", 64)
	}
	observe(shield.Peer{Key: "other"}, "private.example", "other", 0)
	if other := traceRequest(shield.Lookup{Trace: "read", Scope: "other"}, p); len(other.Events) != 0 || other.Until != 0 {
		t.Fatal("shared across login sessions")
	}
	events := traceRequest(req, p).Events
	if len(events) != 50 || events[0].Result != "Blocked service" {
		t.Fatal("missing cap or classification")
	}
	events[0].Domain = "copy.example"
	if traceRequest(req, p).Events[0].Domain != "test.example" {
		t.Fatal("mutable diagnostic state")
	}
	diag.windows[p.Key].data.Until = 1
	if traceRequest(req, p).Until != 0 || tracing.Load() != 0 {
		t.Fatal("expired window")
	}
	traceRequest(start, p)
	pruneDiagnostics(nil)
	if traceRequest(req, p).Until != 0 || tracing.Load() != 0 {
		t.Fatal("revoked peer")
	}
}
func TestShieldServiceAndPublicWifiPolicy(t *testing.T) {
	p := shield.Peer{Key: "peer", Profile: "Family", Services: 8}
	hardened.Store(p.Key, true)
	defer pruneDiagnostics(nil)
	if effective(p).Filters() != 15 || effective(p).Profile != "Family" {
		t.Fatal("lost family restrictions")
	}
	if verdict("music.youtube.com", p, nil, 1) != 64 || verdict("notyoutube.com", p, nil, 1) != 0 {
		t.Fatal("service suffix")
	}
	p.Rules = []shield.Rule{{Domain: "music.youtube.com", Allow: true, Until: 3}}
	if verdict("music.youtube.com", p, nil, 1) != 0 || verdict("music.youtube.com", p, nil, 3) != 64 {
		t.Fatal("exception precedence")
	}
	pruneDiagnostics(nil)
	if effective(p).Filters() != 11 {
		t.Fatal("revocation did not clear extra coverage")
	}
}

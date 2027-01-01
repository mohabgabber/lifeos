package main

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPasswordProtection(t *testing.T) {
	db := financeTestDatabase(t)
	s := server{db: db, secure: true, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	if err := s.containerReset(t.Context(), "a@example.test", "temporary-password"); err != nil {
		t.Fatal(err)
	}
	api := s.handler()
	login := func(email, password, address string) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"email":%q,"password":%q}`, email, password)
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(body))
		req.RemoteAddr = address + ":5678"
		req.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		return w
	}
	// Concurrent reservations must share one limit even with different addresses.
	replies := make(chan int, 8)
	for i := range 8 {
		go func() { replies <- login("  A@EXAMPLE.test ", "invalid-password", fmt.Sprintf("192.0.2.%d", i+1)).Code }()
	}
	counts := map[int]int{}
	for range 8 {
		counts[<-replies]++
	}
	if counts[401] != 5 || counts[429] != 3 {
		t.Fatal(counts)
	}
	blocked := login("a@example.test", "temporary-password", "198.51.100.3")
	if blocked.Code != 429 || blocked.Header().Get("Retry-After") == "" {
		t.Fatal("rotating networks bypassed limit")
	}
	for _, window := range passwordWindows[1:] {
		if _, err := db.Exec("UPDATE limits SET expires=now()-interval '1 second' WHERE bucket=$1", passwordBucket("a@example.test", 600)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("UPDATE limits SET hits=$2 WHERE bucket=$1", passwordBucket("a@example.test", window.seconds), window.attempts); err != nil {
			t.Fatal(err)
		}
		if w := login("a@example.test", "temporary-password", "198.51.100.3"); w.Code != 429 {
			t.Fatal("long duration limit", window)
		}
		if _, err := db.Exec("DELETE FROM limits WHERE bucket=$1", passwordBucket("a@example.test", window.seconds)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.containerReset(t.Context(), "a@example.test", "new-password-test"); err != nil {
		t.Fatal(err)
	}
	if w := login("a@example.test", "new-password-test", "198.51.100.3"); w.Code != 200 {
		t.Fatalf("container reset: %d", w.Code)
	}
	if w := login("a@example.test", "temporary-password", "198.51.100.3"); w.Code != 401 {
		t.Fatal("old password accepted")
	}
	for i := range 6 {
		w := login("nobody@example.test", "invalid-password", "192.0.2.140")
		if (i < 5 && w.Code != 401) || (i == 5 && w.Code != 429) {
			t.Fatalf("different limit for unknown account: %d", w.Code)
		}
	}
}
func TestAuthenticatedProxyBoundary(t *testing.T) {
	t.Setenv("TRUSTED_PROXY_CIDRS", "10.0.0.2/32")
	s := server{secure: true}
	req := httptest.NewRequest("POST", "/api/login", nil)
	req.RemoteAddr = "192.0.2.3:80"
	req.Header.Set("X-Real-IP", "2001:db8:1234:5678::4")
	if s.peer(req) != "192.0.2.3" {
		t.Fatal("untrusted header")
	}
	req.RemoteAddr = "10.0.0.2:80"
	if s.peer(req) != "2001:db8:1234:5678::/64" {
		t.Fatal("IPv6 grouping")
	}
}

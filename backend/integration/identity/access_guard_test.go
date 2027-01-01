package identity

import (
	"fmt"
	"lifeos/backend"
	identitymodel "lifeos/backend/identity/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPasswordProtection(t *testing.T) {
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Secure: true, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	if err := identitymodel.ContainerReset(&s, t.Context(), "a@example.test", "temporary-password"); err != nil {
		t.Fatal(err)
	}
	api := backend.Handler(&s)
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
	for _, window := range identitymodel.PasswordWindows[1:] {
		if _, err := db.Exec("UPDATE limits SET expires=now()-interval '1 second' WHERE bucket=$1", identitymodel.PasswordBucket("a@example.test", 600)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("UPDATE limits SET hits=$2 WHERE bucket=$1", identitymodel.PasswordBucket("a@example.test", window.Seconds), window.Attempts); err != nil {
			t.Fatal(err)
		}
		if w := login("a@example.test", "temporary-password", "198.51.100.3"); w.Code != 429 {
			t.Fatal("long duration limit", window)
		}
		if _, err := db.Exec("DELETE FROM limits WHERE bucket=$1", identitymodel.PasswordBucket("a@example.test", window.Seconds)); err != nil {
			t.Fatal(err)
		}
	}
	if err := identitymodel.ContainerReset(&s, t.Context(), "a@example.test", "new-password-test"); err != nil {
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

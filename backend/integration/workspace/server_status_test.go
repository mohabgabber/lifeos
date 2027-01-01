package workspace

import (
	"io"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"lifeos/backend/serverinfo"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestServerStatus(t *testing.T) {
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	if _, err := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('one','finance','fixture')"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LIFEOS_BACKUP_AT", "2026-01-01T10:30:00Z")
	t.Setenv("LIFEOS_RESTORE_TEST_AT", time.Now().Add(time.Hour).Format(time.RFC3339))
	t.Setenv("LIFEOS_DIARY_LIMIT_MB", "2048")
	t.Setenv("LIFEOS_CINEMA_LIMIT_MB", "6144")
	t.Setenv("LIFEOS_MUSIC_LIMIT_MB", "99999999")
	t.Setenv("LIFEOS_HEALTH_LIMIT_MB", "hidden")
	s.Traffic.Sent.Store(93)
	s.Traffic.Received.Store(34)
	call := integrationfixtures.SettingsClient(t, &s)
	const path = "v1/settings/server"
	call("absent", path, nil, 401)
	call("two", path, nil, 403)
	call("one", "state", nil, 423)
	got := call("one", path, nil, 200)
	snapshot := got["responses"].(platform.Fields)
	if len(snapshot) != 4 || snapshot["count"] != float64(3) || snapshot["clientErrors"] != float64(3) || snapshot["serverErrors"] != float64(0) {
		t.Fatal("unexpected response aggregate", snapshot)
	}
	again := call("one", path, nil, 200)["responses"].(platform.Fields)
	if again["p50Millis"] == nil || again["p95Millis"] == nil || again["count"] != float64(4) {
		t.Fatal(again)
	}
	for k := range got {
		switch k {
		case "responses", "receivedBytes", "sentBytes", "channel", "revision", "uptimeSeconds", "sampledAt", "backupAt", "connections", "maxConnections", "heapBytes", "cpuMillis", "limits", "diskTotalBytes", "diskAvailableBytes":
		default:
			t.Fatalf("unexpected diagnostic key %s", k)
		}
	}
	if got["sentBytes"] != float64(93) || got["receivedBytes"] != float64(34) || got["backupAt"] != "2026-01-01T10:30:00Z" || got["heapBytes"] == nil || got["sampledAt"] == nil {
		t.Fatal("bad snapshot")
	}
	limits := map[string]any{}
	for _, row := range got["limits"].([]any) {
		limit := row.(platform.Fields)
		if len(limit) > 2 {
			t.Fatal("non-configuration fields exposed")
		}
		limits[limit["app"].(string)] = limit["limitBytes"]
	}
	for _, app := range []string{"diary", "health", "mind", "music", "toolbox", "projects"} {
		if _, ok := limits[app]; !ok {
			t.Fatalf("missing quota for %s", app)
		}
	}
	if len(limits) != 6 || limits["diary"] != float64(2048<<20) || limits["cinema"] != nil || limits["music"] != nil || limits["health"] != nil {
		t.Fatal("wrong quotas", limits)
	}
	call("one", "state", nil, 423)
	if _, err := db.Exec("UPDATE members SET active=false WHERE id='one'"); err != nil {
		t.Fatal(err)
	}
	call("one", path, nil, 401)
}

func TestServiceTraffic(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var traffic platform.ServiceTraffic
	body := strings.Repeat("stream", 30000)
	srv := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, e := io.Copy(io.Discard, r.Body); e != nil {
			t.Error(e)
			return
		}
		if _, e := io.Copy(w, struct{ io.Reader }{strings.NewReader(body)}); e != nil {
			t.Error(e)
		}
	})}
	defer srv.Close()
	go srv.Serve(serverinfo.MeteredListener{Listener: ln, Traffic: &traffic})
	client := http.Client{Timeout: 5 * time.Second}
	res, err := client.Post("http://"+ln.Addr().String(), "text/plain", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got, err := io.ReadAll(res.Body)
	if err != nil || string(got) != body {
		t.Fatal("interrupted response")
	}
	for _, n := range []uint64{traffic.Sent.Load(), traffic.Received.Load()} {
		if n <= uint64(len(body)) || n >= uint64(len(body)+8192) {
			t.Errorf("unexpected byte count %d", n)
		}
	}
}

func TestBoundedTimings(t *testing.T) {
	var sample platform.ResponseTimings
	if sample.Snapshot()["p50Millis"] != nil {
		t.Fatal("empty sample returned a latency")
	}
	for i := 1; i <= 100; i++ {
		sample.Record(time.Duration(i)*time.Millisecond, 200)
	}
	sample.Record(30*time.Second, 500)
	sample.Record(time.Second, 409)
	got := sample.Snapshot()
	if got["p50Millis"] != 50.0 || got["p95Millis"] != 95.0 || got["serverErrors"] != 1 || got["clientErrors"] != 1 {
		t.Fatal(got)
	}
	for range platform.ResponseWindow {
		sample.Record(3550*time.Microsecond, 200)
	}
	got = sample.Snapshot()
	if got["count"] != platform.ResponseWindow || got["p95Millis"] != 3.55 || got["serverErrors"] != 0 || got["clientErrors"] != 0 {
		t.Fatal(got)
	}
	done := make(chan bool, 6)
	for range 6 {
		go func() {
			for i := range 200 {
				sample.Record(time.Millisecond, 200)
				if i%10 == 0 {
					sample.Snapshot()
				}
			}
			done <- true
		}()
	}
	for range 6 {
		<-done
	}
	if sample.Snapshot()["p50Millis"] != 1.0 {
		t.Fatal("concurrent updates dropped")
	}
}

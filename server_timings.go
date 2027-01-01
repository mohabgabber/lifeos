package main

import (
	"slices"
	"sync"
	"time"
)

// A fixed-size window of timing/status pairs. No URL, account, timestamps,
// headers, request data or per-application identifiers are retained.
const responseWindow = 1024

type responseSample struct {
	elapsed time.Duration
	code    int
}
type responseTimings struct {
	mu    sync.Mutex
	ring  [responseWindow]responseSample
	next  int
	count int
}

func (t *responseTimings) record(elapsed time.Duration, status int) {
	t.mu.Lock()
	t.ring[t.next] = responseSample{elapsed, status}
	t.next = (t.next + 1) % len(t.ring)
	t.count = min(t.count+1, len(t.ring))
	t.mu.Unlock()
}

func (t *responseTimings) snapshot() fields {
	t.mu.Lock()
	recent := slices.Clone(t.ring[:t.count])
	t.mu.Unlock()
	var client, server int
	values := make([]time.Duration, 0, len(recent))
	for _, v := range recent {
		switch {
		case v.code >= 500:
			server++
		case v.code >= 400:
			client++
		default:
			values = append(values, v.elapsed)
		}
	}
	out := fields{"count": len(recent), "clientErrors": client, "serverErrors": server, "capacity": responseWindow}
	if n := len(values); n > 0 {
		slices.Sort(values)
		ms := func(q int) float64 {
			return float64(values[(q*n-1)/100].Round(time.Microsecond)) / float64(time.Millisecond)
		}
		out["p50Millis"] = ms(50)
		out["p95Millis"] = ms(95)
	}
	return out
}

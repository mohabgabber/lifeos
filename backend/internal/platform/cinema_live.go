package platform

import (
	"sync"
)

// Content IDs are immutable. Cache only technical metadata after rechecking
// the request's stream grant. No media, titles or session identifiers are stored.
type CinemaProbe struct {
	Codec   string  `json:"-"`
	Seconds float64 `json:"-"`
}

type cinemaProbeCache struct {
	mu      sync.Mutex
	entries map[string]CinemaProbe
}

func (c *cinemaProbeCache) Get(id string) (CinemaProbe, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.entries[id]
	return p, ok
}

func (c *cinemaProbeCache) Put(id string, p CinemaProbe) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]CinemaProbe)
	}
	if len(c.entries) >= 256 {
		for k := range c.entries {
			delete(c.entries, k)
			break
		}
	}
	c.entries[id] = p
}

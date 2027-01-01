package main

import (
	"encoding/binary"
	"slices"
	"testing"
)

func TestMixMeasurements(t *testing.T) {
	b := make([]byte, 160*1000)
	for i := 0; i < 1000; i += 50 {
		for j := 0; j < 40; j++ {
			binary.LittleEndian.PutUint16(b[160*i+2*j:], 15000)
		}
	}
	p := measurePulse(b)
	if p.bpm != 120 || p.energy <= 0 {
		t.Fatal(p)
	}
	profiles := map[string]sonicProfile{"a": {.22, 110, 3}, "b": {1, 130, 4}, "c": {.23, 115, 3}}
	if got := flowOrder([]string{"a", "b", "d", "c", "e"}, profiles, map[string]bool{"d": true}, "harmonic"); !slices.Equal(got, []string{"a", "c", "b", "e", "d"}) {
		t.Fatal(got)
	}
}

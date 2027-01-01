package main

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func TestPlayerRelayAcrossHosts(t *testing.T) {
	now := time.Now()
	for _, action := range []string{"move", "seek"} {
		h, _ := demoConnect(now)
		cmd := connectInput{Session: h.session, Item: h.item, Occurrence: h.occurrence, Action: action, Nonce: "cross-node"}
		sender := "phone"
		if action == "move" {
			cmd.Target = "phone"
			sender = "pc"
		} else {
			cmd.Value = 32
		}
		if err := h.enqueue(cmd, sender, now); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(h.snapshot())
		if err != nil {
			t.Fatal(err)
		}
		var s relaySnapshot
		if err = json.Unmarshal(data, &s); err != nil {
			t.Fatal(err)
		}
		peer := s.hub()
		if peer.session != h.session || peer.owner != "pc" || peer.item != "same" || peer.occurrence != "first" || len(peer.devices) != 2 || peer.state.Queue.Entries[1] != "second" || !peer.touched.Equal(now) {
			t.Fatal("session did not survive serialization")
		}
		if action == "move" {
			if peer.move == nil || peer.move.stage != "prepare" || peer.move.to != "phone" || peer.move.from != "pc" || peer.move.nonce != cmd.Nonce || !peer.move.until.After(now) {
				t.Fatal("handoff lost")
			}
		} else {
			if len(peer.commands) != 1 || peer.commands[0].Value != 32 || peer.commands[0].sender != "phone" || !peer.commands[0].expires.After(now) {
				t.Fatal("queued command lost")
			}
			if err := peer.enqueue(cmd, sender, now); err != nil || len(peer.commands) != 1 {
				t.Fatal("duplicate command", err)
			}
		}
	}
	if relayKey("cinema/one") == relayKey("music/one") || relayKey("music/one") == relayKey("music/two") {
		t.Fatal("relay scopes overlap")
	}
}

func TestWaveAnalysisParsesBoundedIntervalsAndDiscardsTags(t *testing.T) {
	var profile waveProfile
	lines := []byte("title: private words\n[silencedetect @ ptr] silence_start: 1.2\n[silencedetect @ ptr] silence_end: 3.6 | silence_duration: 2.4\n[silencedetect @ ptr] silence_start: NaN\n[silencedetect @ ptr] silence_end: 8.2\n[Parsed_ebur128_2 @ ptr] Summary:\n I: -15.6 LUFS\n Peak: -1.4 dBFS\n")
	for len(lines) > 0 {
		n := min(9, len(lines))
		_, _ = profile.Write(lines[:n])
		lines = lines[n:]
	}
	if len(profile.Pauses) != 1 || profile.Pauses[0] != [2]float64{1.2, 3.6} {
		t.Fatal(profile.Pauses)
	}
	out := profile.response()
	peak, ok := out["samplePeak"].(float64)
	if out["integrated"] != -15.6 || !ok || peak < .84 || peak > .86 {
		t.Fatal(out)
	}
	raw, err := json.Marshal(profile)
	if err != nil || bytes.Contains(raw, []byte("private")) {
		t.Fatal("raw decoder log retained", err)
	}
}

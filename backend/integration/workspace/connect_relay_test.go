package workspace

import (
	"bytes"
	"encoding/json"
	integrationfixtures "lifeos/backend/integration/fixtures"
	musicmodel "lifeos/backend/music/model"
	"testing"
	"time"
)

func TestPlayerRelayAcrossHosts(t *testing.T) {
	now := time.Now()
	for _, action := range []string{"move", "seek"} {
		h, _ := integrationfixtures.DemoConnect(now)
		cmd := musicmodel.ConnectInput{Session: h.Session, Item: h.Item, Occurrence: h.Occurrence, Action: action, Nonce: "cross-node"}
		sender := "phone"
		if action == "move" {
			cmd.Target = "phone"
			sender = "pc"
		} else {
			cmd.Value = 32
		}
		if err := h.Enqueue(cmd, sender, now); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(h.Snapshot())
		if err != nil {
			t.Fatal(err)
		}
		var s musicmodel.RelaySnapshot
		if err = json.Unmarshal(data, &s); err != nil {
			t.Fatal(err)
		}
		peer := s.Hub()
		if peer.Session != h.Session || peer.Owner != "pc" || peer.Item != "same" || peer.Occurrence != "first" || len(peer.Devices) != 2 || peer.State.Queue.Entries[1] != "second" || !peer.Touched.Equal(now) {
			t.Fatal("session did not survive serialization")
		}
		if action == "move" {
			if peer.Move == nil || peer.Move.Stage != "prepare" || peer.Move.To != "phone" || peer.Move.From != "pc" || peer.Move.Nonce != cmd.Nonce || !peer.Move.Until.After(now) {
				t.Fatal("handoff lost")
			}
		} else {
			if len(peer.Commands) != 1 || peer.Commands[0].Value != 32 || peer.Commands[0].Sender != "phone" || !peer.Commands[0].Expires.After(now) {
				t.Fatal("queued command lost")
			}
			if err := peer.Enqueue(cmd, sender, now); err != nil || len(peer.Commands) != 1 {
				t.Fatal("duplicate command", err)
			}
		}
	}
	if musicmodel.RelayKey("cinema/one") == musicmodel.RelayKey("music/one") || musicmodel.RelayKey("music/one") == musicmodel.RelayKey("music/two") {
		t.Fatal("relay scopes overlap")
	}
}

func TestWaveAnalysisParsesBoundedIntervalsAndDiscardsTags(t *testing.T) {
	var profile musicmodel.WaveProfile
	lines := []byte("title: private words\n[silencedetect @ ptr] silence_start: 1.2\n[silencedetect @ ptr] silence_end: 3.6 | silence_duration: 2.4\n[silencedetect @ ptr] silence_start: NaN\n[silencedetect @ ptr] silence_end: 8.2\n[Parsed_ebur128_2 @ ptr] Summary:\n I: -15.6 LUFS\n Peak: -1.4 dBFS\n")
	for len(lines) > 0 {
		n := min(9, len(lines))
		_, _ = profile.Write(lines[:n])
		lines = lines[n:]
	}
	if len(profile.Pauses) != 1 || profile.Pauses[0] != [2]float64{1.2, 3.6} {
		t.Fatal(profile.Pauses)
	}
	out := profile.Response()
	peak, ok := out["samplePeak"].(float64)
	if out["integrated"] != -15.6 || !ok || peak < .84 || peak > .86 {
		t.Fatal(out)
	}
	raw, err := json.Marshal(profile)
	if err != nil || bytes.Contains(raw, []byte("private")) {
		t.Fatal("raw decoder log retained", err)
	}
}

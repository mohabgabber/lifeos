package media

import (
	integrationfixtures "lifeos/backend/integration/fixtures"
	musicmodel "lifeos/backend/music/model"
	"testing"
	"time"
)

func TestConnectOrderAndOccurrence(t *testing.T) {
	now := time.Now()
	h, s := integrationfixtures.DemoConnect(now)
	cmd := musicmodel.ConnectInput{Session: h.Session, Item: h.Item, Occurrence: h.Occurrence, Action: "seek", Value: 30, Nonce: "one"}
	if err := h.Enqueue(cmd, "phone", now); err != nil {
		t.Fatal(err)
	}
	if err := h.Enqueue(cmd, "phone", now); err != nil || len(h.Commands) != 1 {
		t.Fatal("duplicated request", err)
	}
	cmd.Nonce = "two"
	cmd.Value = 31
	if err := h.Enqueue(cmd, "phone", now); err != nil || len(h.Commands) != 1 || h.Receipts["one"] != "superseded" {
		t.Fatal("coalescing", err)
	}
	cmd.Action = "pause"
	cmd.Nonce = "three"
	if err := h.Enqueue(cmd, "phone", now); err != nil || len(h.Commands) != 2 {
		t.Fatal("ordering", err)
	}
	s.Queue.Index = 1
	h.Publish("pc", s, now)
	if len(h.Commands) > 0 || h.Session == cmd.Session || h.Receipts["three"] != "expired" {
		t.Fatal("prior occurrence leaked")
	}
	cmd.Nonce = "stale"
	if err := h.Enqueue(cmd, "phone", now); err == nil {
		t.Fatal("late command affected a repeated track")
	}
	s.Queue.Entries = []string{"one", "one", "other"}
	if s.Valid() {
		t.Fatal("ambiguous occurrences")
	}
}

func TestConnectReadinessAndFailure(t *testing.T) {
	now := time.Now()
	h, s := integrationfixtures.DemoConnect(now)
	cmd := musicmodel.ConnectInput{Session: h.Session, Item: h.Item, Occurrence: h.Occurrence, Action: "move", Nonce: "one", Target: "phone"}
	if err := h.Enqueue(cmd, "pc", now.Add(7*time.Second)); err == nil {
		t.Fatal("sleeping receiver")
	}
	if err := h.Enqueue(cmd, "pc", now); err != nil || h.Owner != "pc" || h.Move.Stage != "prepare" {
		t.Fatal("premature transfer", err)
	}
	cmd.Nonce = "two"
	if err := h.Enqueue(cmd, "pc", now); err == nil {
		t.Fatal("simultaneous moves")
	}
	s.Queue.Index = 2
	h.Publish("pc", s, now)
	if h.Move != nil || h.Receipts["one"] != "expired" || h.Owner != "pc" {
		t.Fatal("track change must abandon move")
	}
}

func TestConnectRejectsStaleEditsAndLiveSeek(t *testing.T) {
	now := time.Now()
	h, s := integrationfixtures.DemoConnect(now)
	cmd := musicmodel.ConnectInput{Session: h.Session, Item: h.Item, Occurrence: h.Occurrence, Action: "queue", Nonce: "queue", State: &s}
	if err := h.Enqueue(cmd, "phone", now); err == nil {
		t.Fatal("unversioned queue edit")
	}
	s.Live = true
	h.Publish("pc", s, now)
	cmd.Action = "seek"
	if err := h.Enqueue(cmd, "phone", now); err == nil {
		t.Fatal("live seek")
	}
	cmd.Action = "volume"
	cmd.Value = 1.1
	if err := h.Enqueue(cmd, "phone", now); err == nil {
		t.Fatal("invalid volume")
	}
}

func TestCompactUpdatesAreScopedToOneOutputAndRevision(t *testing.T) {
	h, _ := integrationfixtures.DemoConnect(time.Now())
	delta := musicmodel.ConnectInput{Action: "poll", Compact: true, Session: h.Session, Revision: h.QueueRevision, State: &musicmodel.ConnectState{Speed: 1, Queue: musicmodel.MusicQueue{Repeat: "off", Index: 1}}}
	if err := h.Expand(delta, "phone"); err == nil {
		t.Fatal("reader borrowed the owner's sequence")
	}
	if err := h.Expand(delta, "pc"); err != nil || delta.State.Occurrence() != "second" {
		t.Fatal("lost occurrence", err)
	}
	delta.Revision++
	if err := h.Expand(delta, "pc"); err == nil {
		t.Fatal("accepted a stale revision")
	}
	h.State.Live = true
	for _, capability := range h.Capabilities(false) {
		if capability == "seek" {
			t.Fatal("live seek advertised")
		}
	}
	for _, capability := range h.Capabilities(true) {
		if capability == "timer" {
			t.Fatal("unsupported timer advertised")
		}
	}
}

func TestTransferredOutputRequiresPlaybackAndExplicitRollback(t *testing.T) {
	now := time.Now()
	h, s := integrationfixtures.DemoConnect(now)
	s.Playing = true
	h.Receipts["move"] = "pending"
	transfer := &musicmodel.ConnectMove{From: "pc", To: "phone", Nonce: "move", Stage: "commit", Until: now.Add(time.Second), Snapshot: s}
	h.Accept(transfer, now, true)
	if h.Owner != "phone" || h.Move != transfer || h.State.Playing || h.Receipts["move"] != "pending" {
		t.Fatal("destination must first verify playback")
	}
	in := musicmodel.ConnectInput{Action: "stopped", Nonce: "move", Session: h.Session}
	if h.Settle("pc", in, now) == nil || h.Settle("phone", in, now.Add(time.Minute)) == nil {
		t.Fatal("a stale or untrusted source cannot demand recovery")
	}
	if err := h.Settle("phone", in, now); err != nil || h.Owner != "phone" || transfer.Stage != "recover" {
		t.Fatal("a stop permits reauthorization, not immediate ownership")
	}
	if h.Settle("phone", in, now) == nil {
		t.Fatal("a repeated stop must not extend recovery")
	}
	h.Accept(transfer, now, true)
	in.Action = "confirmed"
	in.Session = h.Session
	in.State = &s
	s.Queue.Index = 1
	if h.Settle("phone", in, now) == nil {
		t.Fatal("duplicate track occurrence changed")
	}
	s.Queue.Index = 0
	if err := h.Settle("phone", in, now); err != nil || h.Move != nil || !h.State.Playing || h.Receipts["move"] != "applied" {
		t.Fatal("healthy output not confirmed")
	}
}

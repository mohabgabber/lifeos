package shield

import "testing"

func TestAppliedRevisionBoundToPolicy(t *testing.T) {
	p := Peer{ID: "one", Key: "first", Slot: 20, Modules: 4}
	previous := p.Revision("a", 0)
	if previous == p.Revision("b", 0) || previous == p.Revision("a", 1) || previous != p.Revision("a", 0) {
		t.Fatal("invalid gateway or filter binding")
	}
	p.TorTCP = true
	if previous == p.Revision("a", 0) {
		t.Fatal("accepted stale direct route")
	}
	p.TorTCP = false
	p.Key = "replacement"
	if previous == p.Revision("a", 0) {
		t.Fatal("accepted revoked peer")
	}
}

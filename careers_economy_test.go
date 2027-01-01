package main

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestCareerCounterpartyIsolation(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	d := dealTape{Status: "open"}
	var cmd dealCommand
	if e := json.Unmarshal([]byte(`{"price":3200,"earnout":150,"months":12,"stake":95,"hours":24,"private":"NEVER SHARE"}`), &cmd); e != nil {
		t.Fatal(e)
	}
	move := func(who, what string, c dealCommand, want bool) {
		t.Helper()
		err := d.play(who, what, c, now)
		if (err == nil) != want {
			t.Fatal(who, what, err)
		}
		now = now.Add(time.Second)
	}
	move("buyer", "offer", cmd, true)
	move("buyer", "accept", cmd, false)
	move("outsider", "accept", cmd, false)
	cmd.Price = 3350
	move("seller", "offer", cmd, true)
	move("seller", "accept", cmd, false)
	move("buyer", "accept", dealCommand{}, true)
	move("seller", "walk", dealCommand{}, false)
	move("buyer", "offer", cmd, false)
	cmd.Amount = -3400
	move("buyer", "adjust", cmd, false)
	cmd.Amount = -70
	move("buyer", "adjust", cmd, true)
	move("seller", "accept", dealCommand{}, true)
	move("seller", "share", cmd, false)
	if d.Status != "settled" || d.Terms.Price != 3350 || *d.Adjustment != -70 || d.Events[0].Terms.Price != 3200 || len(d.Events) != 5 {
		t.Fatal(d)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	item := appItem{ID: "meridian", Kind: "deal", owner: "a", Parent: "b", Audience: "private", Data: raw}
	people := map[string]string{"a": "A", "b": "B", "c": "C"}
	if _, e := renderCareerDeal(item, "c", people, now); e == nil {
		t.Fatal("unrelated member read a negotiation")
	}
	buyer, err := renderCareerDeal(item, "a", people, now)
	if err != nil {
		t.Fatal(err)
	}
	seller, err := renderCareerDeal(item, "b", people, now)
	if err != nil || seller.Limit >= buyer.Limit || seller.Role != "seller" || buyer.Role != "buyer" || seller.Score == nil || buyer.Score == nil || !reflect.DeepEqual(buyer.Events, seller.Events) {
		t.Fatal("shared terms or asymmetric mandate", err)
	}
	item.Audience = "household"
	if dealParticipant(item, "a") != "" {
		t.Fatal("invalid audience")
	}
}
func TestCareerProposalTimeout(t *testing.T) {
	now := time.Now()
	d := dealTape{Status: "open"}
	cmd := dealCommand{dealTerms: dealTerms{Price: 3800, Stake: 100, Months: 24}, Hours: 1}
	if d.play("seller", "offer", cmd, now) != nil {
		t.Fatal("offer")
	}
	end := now.Add(time.Hour)
	if d.play("buyer", "accept", dealCommand{}, end) == nil || d.Pending != nil || d.Events[1].Action != "expired" {
		t.Fatal("expired proposal accepted")
	}
	if d.play("buyer", "walk", dealCommand{}, end) != nil || d.Status != "walked" || d.Terms != nil {
		t.Fatal("failed to record no deal")
	}
	if d.play("buyer", "offer", cmd, end) == nil {
		t.Fatal("reopened closed tape")
	}
}

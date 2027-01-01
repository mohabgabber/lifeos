package worklab

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	worklabmodel "lifeos/backend/worklab/model"
	"reflect"
	"testing"
	"time"
)

func TestCareerCounterpartyIsolation(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	d := worklabmodel.DealTape{Status: "open"}
	var cmd worklabmodel.DealCommand
	if e := json.Unmarshal([]byte(`{"price":3200,"earnout":150,"months":12,"stake":95,"hours":24,"private":"NEVER SHARE"}`), &cmd); e != nil {
		t.Fatal(e)
	}
	move := func(who, what string, c worklabmodel.DealCommand, want bool) {
		t.Helper()
		err := d.Play(who, what, c, now)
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
	move("buyer", "accept", worklabmodel.DealCommand{}, true)
	move("seller", "walk", worklabmodel.DealCommand{}, false)
	move("buyer", "offer", cmd, false)
	cmd.Amount = -3400
	move("buyer", "adjust", cmd, false)
	cmd.Amount = -70
	move("buyer", "adjust", cmd, true)
	move("seller", "accept", worklabmodel.DealCommand{}, true)
	move("seller", "share", cmd, false)
	if d.Status != "settled" || d.Terms.Price != 3350 || *d.Adjustment != -70 || d.Events[0].Terms.Price != 3200 || len(d.Events) != 5 {
		t.Fatal(d)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	item := platform.AppItem{ID: "meridian", Kind: "deal", Owner: "a", Parent: "b", Audience: "private", Data: raw}
	people := map[string]string{"a": "A", "b": "B", "c": "C"}
	if _, e := worklabmodel.RenderCareerDeal(item, "c", people, now); e == nil {
		t.Fatal("unrelated member read a negotiation")
	}
	buyer, err := worklabmodel.RenderCareerDeal(item, "a", people, now)
	if err != nil {
		t.Fatal(err)
	}
	seller, err := worklabmodel.RenderCareerDeal(item, "b", people, now)
	if err != nil || seller.Limit >= buyer.Limit || seller.Role != "seller" || buyer.Role != "buyer" || seller.Score == nil || buyer.Score == nil || !reflect.DeepEqual(buyer.Events, seller.Events) {
		t.Fatal("shared terms or asymmetric mandate", err)
	}
	item.Audience = "household"
	if worklabmodel.DealParticipant(item, "a") != "" {
		t.Fatal("invalid audience")
	}
}

func TestCareerProposalTimeout(t *testing.T) {
	now := time.Now()
	d := worklabmodel.DealTape{Status: "open"}
	cmd := worklabmodel.DealCommand{DealTerms: worklabmodel.DealTerms{Price: 3800, Stake: 100, Months: 24}, Hours: 1}
	if d.Play("seller", "offer", cmd, now) != nil {
		t.Fatal("offer")
	}
	end := now.Add(time.Hour)
	if d.Play("buyer", "accept", worklabmodel.DealCommand{}, end) == nil || d.Pending != nil || d.Events[1].Action != "expired" {
		t.Fatal("expired proposal accepted")
	}
	if d.Play("buyer", "walk", worklabmodel.DealCommand{}, end) != nil || d.Status != "walked" || d.Terms != nil {
		t.Fatal("failed to record no deal")
	}
	if d.Play("buyer", "offer", cmd, end) == nil {
		t.Fatal("reopened closed tape")
	}
}

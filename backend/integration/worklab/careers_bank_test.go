package worklab

import (
	"bytes"
	"encoding/json"
	worklabmodel "lifeos/backend/worklab/model"
	"testing"
)

func bankTestSnapshot(t *testing.T, s worklabmodel.BankState) []byte {
	t.Helper()
	buf, err := json.Marshal(s.Snapshot(11))
	if err != nil {
		t.Fatal(err)
	}
	return buf
}

func TestBankMandatesRelease(t *testing.T) {
	var s worklabmodel.BankState
	ask := worklabmodel.CareerInput{Key: "ask", Track: "meridian", ID: "AR07"}
	if s.Act(worklabmodel.CareerInput{Key: "ask", Track: "iris", ID: "AR07"}) == nil {
		t.Fatal("cross-mandate request")
	}
	hidden := []byte("seller posted")
	if bytes.Contains(bankTestSnapshot(t, s), hidden) {
		t.Fatal("premature disclosure")
	}
	if err := s.Act(ask); err != nil {
		t.Fatal(err)
	}
	if s.Act(ask) == nil || s.Hour != 1 {
		t.Fatal("duplicate spent time")
	}
	if bytes.Contains(bankTestSnapshot(t, s), hidden) {
		t.Fatal("released before processing")
	}
	s.Advance(2)
	if !bytes.Contains(bankTestSnapshot(t, s), hidden) {
		t.Fatal("missing release")
	}
	if len(s.Snapshot(2)["review"].([]worklabmodel.BankCorrection)) != 2 {
		t.Fatal("correction key must only follow released documents")
	}
	if err := s.Act(worklabmodel.CareerInput{Key: "ask", Track: "iris", ID: "IR18"}); err != nil {
		t.Fatal(err)
	}
	note := "Request reserve and a retention warranty."
	if err := s.Act(worklabmodel.CareerInput{Key: "reply", Track: "iris", ID: "qualify", Salary: 54200, Note: note}); err != nil {
		t.Fatal(err)
	}
	if s.History[len(s.History)-1].Text != "Mark proceeds preliminary until the claim and insurance are resolved." {
		t.Fatal("premature feedback")
	}
	s.Advance(14)
	if err := s.Act(worklabmodel.CareerInput{Key: "ask", Track: "meridian", ID: "FM11"}); err != nil {
		t.Fatal(err)
	}
	snap := bankTestSnapshot(t, s)
	if !bytes.Contains(snap, []byte("Beyond deadline")) || bytes.Contains(snap, []byte("compressor rebuild")) {
		t.Fatal("missed deadline released content")
	}
	if err := s.Act(worklabmodel.CareerInput{Key: "restart"}); err != nil {
		t.Fatal(err)
	}
	if len(s.Archive) != 1 || len(s.Requests) > 0 || len(s.History) > 0 || s.Hour != 0 {
		t.Fatal("rotation reset incomplete")
	}
}

func TestBankStagedHistoricalDisclosure(t *testing.T) {
	var s worklabmodel.BankState
	in := worklabmodel.CareerInput{Key: "duckhorn", ID: "retain", Salary: 1320, Note: "The upside justifies waiting despite operating risk."}
	invalid := in
	invalid.Note = "ok"
	if s.Act(invalid) == nil {
		t.Fatal("allowed empty argument")
	}
	for n := 0; n < 3; n++ {
		if bytes.Contains(bankTestSnapshot(t, s), []byte("11.10 cash")) {
			t.Fatal("revealed final terms")
		}
		if len(s.Snapshot(0)["sources"].([]string)) != n+1 {
			t.Fatal("exhibits out of order")
		}
		if err := s.Act(in); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Contains(bankTestSnapshot(t, s), []byte("11.10 cash")) || s.Act(in) == nil {
		t.Fatal("missing or mutable outcome")
	}
}

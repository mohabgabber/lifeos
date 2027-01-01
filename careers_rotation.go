package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Issuer-only working papers live outside the generic document API.
// A transfer invalidates access, while the learner's portable credentials remain.
type rotationAttempt struct {
	At                                 time.Time
	Stage                              int
	Title, Prompt, Response, Reference string
	Answers                            []int
	Pass                               [6]bool
}
type rotationBook struct {
	Attempts             []rotationAttempt
	Archived, Promotions int
}

func (b rotationBook) rank() int {
	stage := b.Promotions
	for _, entry := range b.Attempts {
		if !slices.Contains(entry.Pass[:], false) {
			stage++
		}
	}
	return min(stage, len(rotationRanks)-1)
}

var rotationRanks = []string{"Intern", "Junior analyst", "Analyst", "Associate", "Team lead"}
var reputationLabels = []string{"Technical competence", "Reliability", "Commercial judgment", "Communication", "Leadership", "Integrity"}

func rotationPrompt(firm string, stage, round int) (string, int) {
	v := openingsByFirm[firm]
	qty := 12 + v.priority*3 + round%8 + stage
	unit := 8 + round%3
	if v.track == "deals" {
		changes := []string{
			"Reconcile the enterprise-to-equity bridge for your analyst.",
			"Exclude a nonrecurring 2m insurance payment in reported EBITDA.",
			"A nonrecurring 2m gain inflated EBITDA. Account for a separate 8m catch-up capital project once.",
			"Review the team’s 50% acquisition. Normalize a 2m one-time gain, deduct 8m deferred investment once and add 6m net synergy PV before applying ownership. Round down.",
			"Allocate a 50% acquisition. A 2m insurance gain inflated EBITDA. Deduct 8m deferred investment, add 6m net synergy PV and include a new 12m debt guarantee excluded from D02. Round down before comparing against a separate 70m capital limit. Use the lower ceiling.",
		}
		expected := qty*unit - 24
		if stage > 0 {
			expected -= 2 * unit
		}
		if stage > 1 {
			expected -= 8
		}
		if stage > 2 {
			expected += 6
		}
		if stage > 3 {
			expected -= 12
		}
		if stage > 2 {
			expected /= 2
		}
		if stage > 3 {
			expected = min(expected, 70)
		}
		bid := expected + 12
		if round%2 == 1 {
			bid = expected - 12
		}
		return fmt.Sprintf("Mandate %d · A junior priced a business at %dm EBITDA × %d. D02 shows EGP 24m net debt. The draft calls %dm equity fair value. A late customer dispute remains unconfirmed. %s Compute your bid ceiling in EGP millions without assuming a loss on the dispute. The committee wants to pay %dm.", round, qty, unit, qty*unit, changes[stage], bid), expected
	}
	net := qty * (unit - 2)
	changes := []string{
		"Verify net dollars after commissions.",
		"Deduct another 1 bp of slippage.",
		"Deduct another 1 bp of slippage and USD 8 of data fees.",
		"Audit the proposed pilot. The junior omitted 1 bp slippage, USD 8 data fees and a USD 6 financing cost.",
		"Allocate capital. Run only 15 lots under the desk limit. Subtract 1 bp slippage plus USD 8 data fees and USD 6 financing costs.",
	}
	lots := qty
	if stage >= 4 {
		lots = 15
	}
	if stage > 0 {
		net = lots * (unit - 3)
	}
	if stage > 1 {
		net -= 8
	}
	if stage > 2 {
		net -= 6
	}
	proposed := net + 12
	if round%2 == 1 {
		proposed = net - 12
	}
	return fmt.Sprintf("File %d · A researcher reports %d bp on %d lots worth USD 10,000 each. Confirmed two-way costs are 2 bp. One execution timestamp remains disputed. %s Calculate net USD assuming this observation is valid. The pilot requires at least USD %d net.", round, unit, qty, changes[stage], proposed), net
}
func rotationReview(firm string, book rotationBook, in careerInput, now time.Time) (rotationAttempt, error) {
	var out rotationAttempt
	stage := book.rank()
	if len(in.Answers) != 6 || len([]rune(strings.TrimSpace(in.Note))) < 24 || len(in.Note) > 1800 {
		return out, bad("Complete the six checks and write a handover of at least 24 characters.")
	}
	a := in.Answers
	for _, n := range a[1:] {
		if n < 0 || n > 2 {
			return out, bad("Choose one response for each check.")
		}
	}
	n := book.Archived + len(book.Attempts) + 1
	prompt, expected := rotationPrompt(firm, stage, n)
	action := n % 2 // odd meets threshold, even misses
	out = rotationAttempt{At: now, Stage: stage, Title: rotationRanks[stage], Prompt: prompt, Response: in.Note, Answers: a, Reference: fmt.Sprintf("Reference result %d. ", expected), Pass: [6]bool{a[0] == expected, a[1] == 1, a[2] == action, a[3] == 2, a[4] == 0, a[5] == 1}}
	if openingsByFirm[firm].track == "deals" {
		out.Reference += "Deduct debt from enterprise value before comparing the bid."
	} else {
		out.Reference += "Each lot earns USD 1 per basis point. Subtract both-way costs once."
	}
	if action == 1 {
		out.Reference += " This passes the numerical screen only. Condition approval on verification."
	} else {
		out.Reference += " Reject the current terms even if the disputed item clears."
	}
	return out, nil
}
func privateAssignment(a appRequest, in careerInput) (any, error) {
	v, ok := openingsByFirm[in.Employer]
	if !ok || v.track != in.Track {
		return nil, forbidden
	}
	person, err := careerRow(a, "profile", true)
	if err != nil {
		return nil, err
	}
	var p careerProfile
	if person.Version == 0 || json.Unmarshal(person.Data, &p) != nil || p.Employer[in.Track] != in.Employer {
		return nil, forbidden
	}
	x, err := careerRow(a, fmt.Sprintf("rotation%d", v.priority), in.Key == "review")
	if err != nil {
		return nil, err
	}
	var book rotationBook
	if x.Version > 0 {
		if err = json.Unmarshal(x.Data, &book); err != nil {
			return nil, err
		}
	}
	if in.Key == "review" {
		if x.Version != in.Version {
			return nil, problem{409, "Reopen this assignment to review the latest packet."}
		}
		attempt, err := rotationReview(in.Employer, book, in, time.Now().UTC())
		if err != nil {
			return nil, err
		}
		book.Attempts = append(book.Attempts, attempt)
		if len(book.Attempts) > 120 {
			book.Archived++
			if !slices.Contains(book.Attempts[0].Pass[:], false) {
				book.Promotions++
			}
			book.Attempts = book.Attempts[len(book.Attempts)-120:]
		}
		x, err = a.save(x, book)
		if err != nil {
			return nil, err
		}
	}
	stage := book.rank()
	prompt, _ := rotationPrompt(in.Employer, stage, book.Archived+len(book.Attempts)+1)
	return fields{"version": x.Version, "prompt": prompt, "attempts": book.Attempts, "dimensions": reputationLabels, "rank": rotationRanks[stage], "stage": stage}, nil
}

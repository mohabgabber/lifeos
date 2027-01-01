package main

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
)

// Only issued records are serialized. Source text for undisclosed items stays
// on the server, outside the searchable lesson and document payloads.
type mandateEvidence struct {
	ID, Title, State, Text string
	Delay                  int
}

var mandateRoom = map[string][]mandateEvidence{
	"meridian": {
		{"AR07", "Ask the controller for delivery receipts", "Supplied", "AR07 · On 28 July, the seller posted EGP 48m before the customer signed acceptance in August. Direct costs of 31m moved into July too. For a cutoff correction reduce sales and receivables by 48, reinstate 31 of stock and reverse the related expense. The disputed job is not Delta Retail.", 3},
		{"TX05", "Request the open tax assessment", "Partial", "TX05 · A 42m payroll levy is in appeal. Counsel permits the summary only. A provision is absent from the latest trial balance. Protect the exposure with a specific indemnity or a price reserve. Do not deduct both.", 2},
		{"FM11", "Interview the warehouse engineer", "Supplied", "FM11 · The delayed compressor rebuild costs 60m. An additional 18m routine repair was incorrectly capitalized on the final day. Expense 18 now and remove it from plant. Keep the future overhaul separate.", 2},
		{"IN03", "Ask the insurer for a loss run", "Supplied", "IN03 · The 24m bank remittance in September is a final property settlement. Remove it from sustainable earnings. Statutory profit is unchanged.", 1},
		{"RP04", "Compare related-party occupancy contracts", "Supplied", "RP04 · A founder charges 14m for a warehouse. Two executable alternatives cost 26m. Normalize annual expense by the gap, with no change to historical cash.", 2},
		{"FX06", "Validate the seller’s bridge formula", "Supplied", "FX06 · Cell K19 in the seller draft subtracts local debt but drops the foreign facility. Translate USD 18m at 50 EGP/USD. The signed bridge uses all debt less unrestricted cash of 200m. Local borrowings total 190m.", 2},
		{"SL09", "Interview the sales director", "Partial", "SL09 · Delta Retail represents 28% of reported revenue. Its tender closes after signing. Model a loss and identify a covenant cure. No decision has been communicated.", 1},
		{"HR08", "Obtain named employee compensation", "Refused", "HR08 · The seller will only release aggregated costs. No employee-level compensation was provided. Request a cost warranty.", 1},
		{"TR19", "Interview treasury on refinancing", "Supplied", "TR19 · The proposed local facility permits 3.0× net debt to recurring EBITDA. The statutory figures alone do not determine borrowing capacity.", 2},
		{"CO11", "Ask about rival bidders", "Partial", "CO11 · Another bidder is seeking exclusivity. The family will discuss an earn-out tied to twelve-month retention. No competing price is confirmed.", 2},
	},
	"iris": {
		{"IR18", "Ask counsel about unresolved claims", "Supplied", "IR18 · An unrecorded 38m insurance shortfall is confirmed against the supplier claim. Treat it as debt-like once. The reserve is separate from the 140m reported net debt.", 2},
		{"IR12", "Interview the founder on retention", "Partial", "IR12 · Three sites depend on the same referring physician. A lock-in agreement is being negotiated. Underwrite flat volumes until it is signed.", 2},
		{"IR21", "Ask the auditor for replacement costs", "Supplied", "IR21 · Diagnostic equipment replacement of 16m is already included in the plan. Taking it out of equity proceeds again double counts.", 1},
		{"IR06", "Request patient billing records", "Refused", "IR06 · The privacy officer declines individual records. Aggregate monthly collections are available only after exclusivity.", 1},
	},
}

type bankTurn struct {
	Case, From, Text, Decision string
	Hour                       int
	Price                      float64
}
type bankCorrection struct {
	ID, Field string
	Amount    int
}

var bankCorrections = []bankCorrection{
	{"AR07", "cutoff", 48}, {"AR07", "cost", 31}, {"TX05", "claim", 42}, {"FM11", "routine", 18}, {"FM11", "plant", 60}, {"IN03", "insurance", 24}, {"RP04", "rent", 12}, {"FX06", "facility", 900},
}

type bankRequest struct {
	Case, ID string
	Hour     int
}
type bankState struct {
	Hour     int
	Requests []bankRequest
	History  []bankTurn
	Retrace  []bankTurn
	Archive  [][]bankTurn
}

var bankCases = []string{"meridian", "iris"}
var bankDeadlines = map[string]int{"meridian": 20, "iris": 14}
var bankSources = []string{
	"June 6 · Third-quarter FY24 release, Exhibit 99.1, highlights. Sales grew 1.4% to USD 92.5m while net income fell 20.7% to USD 13.3m. Adjusted EBITDA rose 5.3% to USD 37.7m. The company reported 2.1× leverage and USD 15.7m cash. Compare the earnings measures before extrapolating the quarter.",
	"Proxy · Background of the merger and forecast cases E and F. A June proposal led to due diligence. The August indication was USD 11.50 per share. At September 30, the board declined USD 10.75. Five-year adjusted EBITDA estimates from FY25 to FY29 ran 184, 205, 225, 242, 259 in E and 184, 203, 221, 237, 252 in F, all USD millions. F includes additional marketing investment.",
	"Proxy · Selected public companies and discounted cash flows. October 2 reference close USD 5.51. The adviser used a 6–12× FY25 adjusted EBITDA comparison implying USD 5.40–12.80 per share. Its DCF indicated USD 10.70–15.50 using 7.25–8.25% discount rates. The board used Case F for the financial review. Decide whether certainty today outweighs standalone upside.",
	"Proxy · Reasons for the merger. On October 6 the board approved the agreement at USD 11.10 cash per eligible share. The price offered liquidity and execution certainty but sacrificed future upside. Form 8-K · Item 2.01 confirms closing on December 24, 2024. The company became a wholly owned subsidiary of the buyer.",
}

func (s bankState) supplied(k, id string) bool {
	for _, r := range s.Requests {
		if r.Case == k && r.ID == id {
			return true
		}
	}
	return false
}
func (s bankState) snapshot(version int) fields {
	room := map[string][]mandateEvidence{}
	for k, items := range mandateRoom {
		for _, item := range items {
			item.Text = ""
			item.State = "Available"
			for _, r := range s.Requests {
				if r.Case == k && r.ID == item.ID {
					due := r.Hour + item.Delay
					item.State = fmt.Sprintf("Due at hour %d", due)
					if due <= s.Hour && due <= bankDeadlines[k] {
						for _, e := range items {
							if e.ID == item.ID {
								item = e
							}
						}
					} else if due > bankDeadlines[k] {
						item.State = "Beyond deadline"
					}
				}
			}
			if !s.supplied(k, item.ID) && s.Hour >= bankDeadlines[k] {
				item.State = "Window closed"
			}
			room[k] = append(room[k], item)
		}
	}
	var review []bankCorrection
	for _, x := range bankCorrections {
		for _, d := range room["meridian"] {
			if d.ID == x.ID && d.Text != "" {
				review = append(review, x)
			}
		}
	}
	return fields{"hour": s.Hour, "version": version, "history": s.History, "archive": s.Archive, "requests": s.Requests, "room": room, "review": review, "retrace": s.Retrace, "sources": bankSources[:min(len(s.Retrace)+1, len(bankSources))]}
}
func (s *bankState) advance(n int) {
	old := s.Hour
	s.Hour = min(s.Hour+n, 24)
	for _, event := range []bankTurn{
		{"iris", "General counsel", "A supplier claim is under review. Replace your earlier indicative proceeds with a supported reserve before hour 14.", "", 4, 0},
		{"meridian", "Managing director", "The board wants an explicit buyer downside ceiling. Include a response to the renewal risk before hour 20.", "", 7, 0},
		{"iris", "General counsel", "IR18 supplement · Counsel has now confirmed 38m above the net debt shown in the teaser. Update the equity bridge.", "", 10, 0},
		{"meridian", "Credit desk", "Quantify the debt cure when 28% of sales is lost. Show the headroom under a 3× limit and point to the model.", "", 15, 0},
	} {
		if old < event.Hour && s.Hour >= event.Hour {
			s.History = append(s.History, event)
		}
	}
}
func (s *bankState) act(in careerInput) error {
	id, k := in.ID, in.Track
	note := strings.TrimSpace(in.Note)
	if len(note) > 5000 || in.Salary < 0 || in.Salary > 100000000 {
		return bad("Shorten the note or check the price.")
	}
	if in.Key == "duckhorn" {
		n := len(s.Retrace)
		if n >= 3 || len([]rune(note)) < 24 || !slices.Contains([]string{"sell", "retain", "negotiate"}, id) || in.Salary < 1 || in.Salary > 5000 {
			return bad("Enter a price from USD 0.01 to 50 and explain your view.")
		}
		s.Retrace = append(s.Retrace, bankTurn{"duckhorn", "You", note, id, n, float64(in.Salary) / 100})
		return nil
	}
	if in.Key == "advance" && s.Hour < 24 {
		s.advance(1)
		return nil
	}
	if in.Key == "restart" && s.Hour >= 20 {
		s.Archive = append(s.Archive, s.History)
		s.Hour = 0
		s.Requests = nil
		s.History = nil
		return nil
	}
	if !slices.Contains(bankCases, k) {
		return bad("Choose an engagement.")
	}
	switch in.Key {
	case "ask":
		if s.Hour >= bankDeadlines[k] || s.supplied(k, id) {
			return bad("The request is closed or was already placed.")
		}
		for _, doc := range mandateRoom[k] {
			if doc.ID == id {
				s.Requests = append(s.Requests, bankRequest{k, id, s.Hour})
				s.advance(1)
				return nil
			}
		}
	case "reply":
		if s.Hour >= 24 || len([]rune(note)) < 24 || !slices.Contains([]string{"proceed", "qualify", "decline"}, id) {
			return bad("Include a decision, evidence and a limitation before end of day three.")
		}
		price := float64(in.Salary) / 100
		s.History = append(s.History, bankTurn{k, "You", note, id, s.Hour, price})
		feedback := "State a condition for revisiting the recommendation."
		if k == "iris" {
			confirmed := s.Hour >= 10 || slices.ContainsFunc(s.Requests, func(r bankRequest) bool { return r.Case == k && r.ID == "IR18" && r.Hour+2 <= s.Hour })
			if math.Abs(price-542) < 0.01 && confirmed {
				feedback = "The proceeds reconcile to the 8× reference less borrowing and the reserve. Check that the replacement asset is already in forecast."
			} else if confirmed {
				feedback = "Reconcile 90m at 8× to 140m net debt and the IR18 claim. Explain any departure."
			} else {
				feedback = "Mark proceeds preliminary until the claim and insurance are resolved."
			}
		} else if price > 4510 {
			feedback = "Explain why the premium above the unadjusted multiple is recoverable or lower your ceiling."
		} else if strings.Contains(note, "28") && strings.Contains(strings.ToLower(note), "debt") {
			feedback = "You raised the customer and leverage risk. Ask for a renewal condition and show the cash cure."
		} else {
			feedback = "Show the impact of the largest customer leaving on debt capacity and price."
		}
		if s.Hour >= bankDeadlines[k] {
			feedback = "Late revision. " + feedback
		}
		s.History = append(s.History, bankTurn{k, "Review desk", feedback, "", s.Hour, 0})
		s.advance(1)
		return nil
	}
	return bad("Choose a valid desk action.")
}
func careerBank(a appRequest, in careerInput) (any, error) {
	if in.Key == "rotation" || in.Key == "review" {
		return privateAssignment(a, in)
	}
	write := in.Key != ""
	x, err := careerRow(a, "mandates", write)
	if err != nil {
		return nil, err
	}
	var s bankState
	if x.Version > 0 {
		if err = json.Unmarshal(x.Data, &s); err != nil {
			return nil, err
		}
	}
	if write {
		if in.Version != x.Version {
			return nil, problem{409, "The desk changed on another device. Refresh to review it."}
		}
		if err = s.act(in); err != nil {
			return nil, err
		}
		x, err = a.save(x, s)
		if err != nil {
			return nil, err
		}
	}
	return s.snapshot(x.Version), nil
}

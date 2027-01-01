package model

import (
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/platform"
	"math"
	"strings"
	"time"
)

// Shared tape is pair-scoped. Seller membership is the parent id, so the
// encrypted record cannot be enumerated by generic household browsing.
// Neither side's mandate, model nor private notes are written to this tape.
type DealTerms struct {
	Price   float64 `json:"price"`
	Stake   float64 `json:"stake"`
	Earnout float64 `json:"earnout"`
	Months  int     `json:"months"`
}

type dealMove struct {
	Action  string     `json:"action"`
	Role    string     `json:"role"`
	At      time.Time  `json:"at"`
	Expires *time.Time `json:"expires,omitempty"`
	Amount  float64    `json:"amount"`
	Note    string     `json:"note,omitempty"`
	Terms   *DealTerms `json:"terms,omitempty"`
}

type DealTape struct {
	Events     []dealMove `json:"events"`
	Status     string     `json:"status"`
	Terms      *DealTerms `json:"terms,omitempty"`
	Pending    *dealMove  `json:"pending,omitempty"`
	Adjustment *float64   `json:"adjustment,omitempty"`
}

type DealCommand struct {
	DealTerms
	Amount float64
	Note   string
	Hours  int
}

type dealView struct {
	DealTape
	ID          string  `json:"id"`
	Version     int     `json:"version"`
	Role        string  `json:"role"`
	Peer        string  `json:"peer"`
	Limit       int     `json:"limit"`
	Probability float64 `json:"probability"`
	Discount    float64 `json:"discount"`
	Score       *int    `json:"score,omitempty"`
}

func (d *DealTape) expire(now time.Time) {
	if d.Pending != nil && d.Pending.Expires != nil && !now.Before(*d.Pending.Expires) {
		d.Events = append(d.Events, dealMove{Action: "expired", Role: d.Pending.Role, At: *d.Pending.Expires})
		d.Pending = nil
	}
}

func (d *DealTape) Play(role, action string, c DealCommand, now time.Time) error {
	d.expire(now)
	if (role != "buyer" && role != "seller") || d.Status != "open" && d.Status != "signed" {
		return platform.Forbidden
	}
	if len(d.Events) >= 480 && action != "walk" && action != "accept" && action != "adjust" {
		return platform.Bad("Close this simulation before starting another round.")
	}
	ev := dealMove{Action: action, Role: role, Note: strings.TrimSpace(c.Note), At: now.UTC()}
	if len(ev.Note) > 16384 {
		return platform.Bad("Choose a text document under 16 KiB.")
	}
	switch action {
	case "offer", "adjust":
		if c.Hours < 1 || c.Hours > 168 {
			return platform.Bad("Set the offer duration from 1 to 168 hours.")
		}
		if action == "offer" {
			if d.Status != "open" || c.Price <= 0 || c.Price > 25000 || c.Earnout < 0 || c.Earnout > 10000 || c.Stake < 51 || c.Stake > 100 || c.Months < 1 || c.Months > 60 {
				return platform.Bad("Review price, stake, earn-out and term.")
			}
			ev.Terms = &c.DealTerms
		} else {
			if d.Status != "signed" || d.Terms == nil || math.Abs(c.Amount) > 5000 || d.Terms.Price+c.Amount < 0 {
				return platform.Bad("Check the settlement against the signed price.")
			}
			ev.Amount = c.Amount
		}
		expires := now.UTC().Add(time.Duration(c.Hours) * time.Hour)
		ev.Expires = &expires
		d.Pending = &ev
	case "accept", "reject":
		if d.Pending == nil || d.Pending.Role == role {
			return platform.Bad("Only a current proposal from the other side can be answered.")
		}
		if action == "accept" {
			if d.Pending.Action == "offer" {
				d.Terms = d.Pending.Terms
				d.Status = "signed"
			} else {
				d.Adjustment = &d.Pending.Amount
				d.Status = "settled"
			}
		}
		d.Pending = nil
	case "walk":
		if d.Status != "open" {
			return platform.Bad("Signed terms must be settled.")
		}
		d.Status = "walked"
		d.Pending = nil
	case "share":
		if ev.Note == "" {
			return platform.Bad("Choose an excerpt or summary to release.")
		}
	default:
		return platform.Bad("Unknown negotiation action.")
	}
	d.Events = append(d.Events, ev)
	return nil
}

func DealParticipant(x platform.AppItem, id string) string {
	if x.Kind != "deal" || x.Audience != "private" || x.Owner == x.Parent || id == "" {
		return ""
	}
	if id == x.Owner {
		return "buyer"
	}
	if id == x.Parent {
		return "seller"
	}
	return ""
}

func RenderCareerDeal(x platform.AppItem, user string, people map[string]string, now time.Time) (dealView, error) {
	var out dealView
	out.Role = DealParticipant(x, user)
	if out.Role == "" {
		return out, platform.Forbidden
	}
	if err := json.Unmarshal(x.Data, &out.DealTape); err != nil {
		return out, err
	}
	out.expire(now)
	out.ID = x.ID
	out.Version = x.Version
	// The participant learns only their own mandate and risk assumptions.
	proof, err := platform.AppProof("careers", user, "deal-mandate", x.ID)
	if err != nil {
		return out, err
	}
	if out.Role == "buyer" {
		out.Peer = people[x.Parent]
		out.Limit = 3900 + int(proof[0])%44*10
		out.Discount = .16
		out.Probability = .65
	} else {
		out.Peer = people[x.Owner]
		out.Limit = 3250 + int(proof[0])%42*10
		out.Discount = .21
		out.Probability = .45
	}
	if out.Status == "walked" {
		score := 75
		out.Score = &score
	}
	if out.Terms != nil {
		t := out.Terms
		value := t.Price + t.Earnout*out.Probability/math.Pow(1+out.Discount, float64(t.Months)/12)
		if out.Adjustment != nil {
			value += *out.Adjustment
		}
		advantage := value*100/t.Stake - float64(out.Limit)
		if out.Role == "buyer" {
			advantage = -advantage
		}
		score := max(0, min(100, int(math.Round(75+advantage/12))))
		out.Score = &score
	}
	return out, nil
}

const dealReadSQL = `SELECT i.id,i.kind,i.parent,i.audience,i.revision,i.owner,i.created,i.changed,i.payload
 FROM lifeos_item i JOIN members b ON b.id=i.owner AND b.active JOIN members s ON s.id=i.parent AND s.active
 WHERE i.app='careers' AND i.kind='deal' AND i.audience='private' AND (i.owner=$1 OR i.parent=$1)`

func CareerNegotiation(a platform.AppRequest, in CareerInput) (any, error) {
	if a.App != "careers" {
		return nil, platform.Forbidden
	}
	if e := a.Check(); e != nil {
		return nil, e
	}
	rows, err := a.Tx.QueryContext(a.Ctx, `SELECT m.id,m.name FROM members m
 LEFT JOIN lifeos_access l ON l.member=m.id
 LEFT JOIN lifeos_app_policy p ON p.member=m.id AND p.app='careers'
 WHERE m.active AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false))) ORDER BY m.name,m.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	people := map[string]string{}
	peers := []platform.Fields{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		people[id] = name
		if id != a.ID {
			peers = append(peers, platform.Fields{"id": id, "name": name})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if in.Key == "peers" {
		return peers, nil
	}
	now := time.Now().UTC()
	if in.Key == "list" {
		page := []dealView{}
		rows, err := a.Tx.QueryContext(a.Ctx, dealReadSQL+" ORDER BY i.changed DESC,i.id DESC", a.ID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			x, err := a.ReadItem(rows)
			if err != nil {
				return nil, err
			}
			if _, ok := people[x.Owner]; !ok {
				continue
			}
			if _, ok := people[x.Parent]; !ok {
				continue
			}
			view, err := RenderCareerDeal(x, a.ID, people, now)
			if err != nil {
				return nil, err
			}
			page = append(page, view)
		}
		return page, rows.Err()
	}
	if in.Key == "invite" {
		if _, ok := people[in.ID]; !ok || in.ID == a.ID {
			return nil, platform.Forbidden
		}
		// Avoid duplicate invitations on lost replies.
		if _, err := a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,573))", a.ID+"/"+in.ID); err != nil {
			return nil, err
		}
		prior, e := a.ReadItem(a.Tx.QueryRowContext(a.Ctx, dealReadSQL+" AND i.owner=$1 AND i.parent=$2 ORDER BY i.changed DESC LIMIT 1 FOR UPDATE OF i", a.ID, in.ID))
		if e == nil {
			v, e := RenderCareerDeal(prior, a.ID, people, now)
			if e != nil {
				return nil, e
			}
			if v.Status == "open" || v.Status == "signed" {
				return v, nil
			}
		} else if !errors.Is(e, sql.ErrNoRows) {
			return nil, e
		}
		d := DealTape{Status: "open", Events: []dealMove{{Action: "invite", Role: "buyer", At: now}}}
		x, err := a.Save(platform.AppItem{Audience: "private", Parent: in.ID, Kind: "deal"}, d)
		if err != nil {
			return nil, err
		}
		return RenderCareerDeal(x, a.ID, people, now)
	}
	x, err := a.ReadItem(a.Tx.QueryRowContext(a.Ctx, dealReadSQL+" AND i.id=$2 FOR UPDATE OF i", a.ID, in.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platform.Missing
	}
	if err != nil {
		return nil, err
	}
	if _, ok := people[x.Owner]; !ok {
		return nil, platform.Forbidden
	}
	if _, ok := people[x.Parent]; !ok {
		return nil, platform.Forbidden
	}
	if in.Version != x.Version {
		return nil, platform.Problem{Code: 409, Text: "The terms changed. Refresh the negotiation before responding."}
	}
	var cmd DealCommand
	if in.Content != nil {
		if err := json.Unmarshal([]byte(*in.Content), &cmd); err != nil {
			return nil, platform.Bad("Invalid proposal.")
		}
	}
	var tape DealTape
	if err = json.Unmarshal(x.Data, &tape); err != nil {
		return nil, err
	}
	if err = tape.Play(DealParticipant(x, a.ID), in.Key, cmd, time.Now()); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(tape)
	if err != nil {
		return nil, err
	}
	if len(raw) > 1<<20 || len(raw) > 900<<10 && (cmd.Note != "" || in.Key == "offer") {
		return nil, platform.Bad("The negotiation file is full. Use a shorter note.")
	}
	encrypted, err := platform.AppSeal("careers", x.Owner, "item/"+x.ID+"/deal", raw, true)
	if err != nil {
		return nil, err
	}
	err = a.Tx.QueryRowContext(a.Ctx, `UPDATE lifeos_item SET payload=$1,revision=revision+1,changed=clock_timestamp()
 WHERE id=$2 AND app='careers' AND kind='deal' AND audience='private' AND owner=$3 AND parent=$4 AND revision=$5
 AND (owner=$6 OR parent=$6) RETURNING revision`, encrypted, x.ID, x.Owner, x.Parent, x.Version, a.ID).Scan(&x.Version)
	if err != nil {
		return nil, err
	}
	x.Data = raw
	if err = a.WriteReceipt(); err != nil {
		return nil, err
	}
	return RenderCareerDeal(x, a.ID, people, time.Now())
}

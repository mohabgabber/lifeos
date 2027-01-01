package model

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/shopspring/decimal"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	weatherpkg "lifeos/backend/weather"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

var ForecastActions = []string{"workspace", "weather"}

var forecastTopics = []string{"Personal", "Economics", "Markets", "Business", "Projects", "Technology", "World events", "Other"}

type prediction struct {
	At     time.Time
	Chance int
	Reason string
}

type forecastEntry struct {
	Question, Topic, Due, Rule, Source, Outcome, Evidence, Symbol, Threshold string
	Resolved                                                                 time.Time
	History                                                                  map[string][]prediction
}

type ForecastStats struct {
	Count, Correct, Chance, Yes, Confidence, Neutral int
	Brier                                            float64
}

func (s *ForecastStats) Add(n int, result string) {
	if result != "Yes" && result != "No" {
		return
	}
	y := 0
	if result == "Yes" {
		y = 100
		s.Yes++
	}
	s.Count++
	if n == 50 {
		s.Neutral++
	}
	s.Chance += n
	s.Confidence += max(n, 100-n)
	if (n > 50 && y == 100) || (n < 50 && y == 0) {
		s.Correct++
	}
	d := float64(n-y) / 100
	s.Brier += d * d
}

func (s ForecastStats) Summary() string {
	if s.Count == 0 {
		return "No scored outcomes"
	}
	label := fmt.Sprintf("%d scored · %.3f Brier · %.0f%% confidence", s.Count, s.Brier/float64(s.Count), float64(s.Confidence)/float64(s.Count))
	if s.Count > s.Neutral {
		label += fmt.Sprintf(" · %.0f%% correct excluding even odds", 100*float64(s.Correct)/float64(s.Count-s.Neutral))
	}
	return label
}

func ForecastHorizon(first time.Time, due string) (int, string) {
	evaluation, _ := time.Parse(time.DateOnly, due)
	started := first.UTC().Truncate(24 * time.Hour)
	days := int(evaluation.Sub(started) / (24 * time.Hour))
	switch {
	case days <= 7:
		return days, "Up to a week"
	case days <= 31:
		return days, "8–31 days"
	case days <= 90:
		return days, "32–90 days"
	default:
		return days, "Over 90 days"
	}
}

func ForecastRevise(f *forecastEntry, person string, v dailymodel.PlanValues, now time.Time) error {
	if f.Outcome != "" || f.Due <= dailymodel.PlanDateStr(now) {
		return platform.Bad("Forecasts close at the start of evaluation day in UTC")
	}
	n, ok := dailymodel.PlanNum(v["chance"], 100)
	if !ok || v["chance"] == "" || len(v["reason"]) > 2500 {
		return platform.Bad("Enter a whole percentage from 0 to 100 and a short explanation")
	}
	if len(f.History[person]) >= 200 {
		return platform.Bad("This forecast has reached its revision limit")
	}
	f.History[person] = append(f.History[person], prediction{now, n, v["reason"]})
	return nil
}

var forecastPrice = regexp.MustCompile(`^[0-9]{1,18}(\.[0-9]{1,18})?$`)

func ForecastRule(v dailymodel.PlanValues, now time.Time) (forecastEntry, error) {
	f := forecastEntry{Question: v["question"], Topic: v["topic"], Due: v["due"], Rule: v["rule"], Source: v["source"], Symbol: strings.ToUpper(v["symbol"]), Threshold: v["threshold"], History: map[string][]prediction{}}
	if strings.TrimSpace(f.Question) == "" || strings.TrimSpace(f.Rule) == "" || len(f.Question) > 280 || !slices.Contains(forecastTopics, f.Topic) || !dailymodel.PlanDate(f.Due) || f.Due <= dailymodel.PlanDateStr(now) || f.Rule == "" || len(f.Rule) > 2000 || len(f.Source) > 2048 {
		return f, platform.Bad("Enter a question, a future evaluation date and a measurable rule")
	}
	if f.Symbol != "" || f.Threshold != "" {
		for _, grade := range MetalGrades {
			if strings.EqualFold("METALS-"+grade, f.Symbol) {
				f.Symbol = "METALS-" + grade
				break
			}
		}
		if !forecastPrice.MatchString(f.Threshold) {
			return f, platform.Bad("Enter the threshold in decimal notation")
		}
		threshold, e := decimal.NewFromString(f.Threshold)
		if e != nil || !threshold.IsPositive() || len(f.Symbol) < 3 || len(f.Symbol) > 80 || strings.ContainsAny(f.Symbol, " \r\n") || v["scope"] == "Household" {
			return f, platform.Bad("Automatic resolution requires a private forecast, a Markets code and a positive threshold")
		}
	}
	return f, nil
}

// Never expose a member's imported, manually entered or position-derived prices.
// Wait for the complete UTC evaluation day. Missing quotes remain unresolved.
func forecastSettle(a platform.AppRequest, x platform.AppItem, f *forecastEntry, now time.Time) error {
	if f.Symbol == "" || f.Outcome != "" || f.Due >= dailymodel.PlanDateStr(now) || !x.Owned || x.Audience != "private" {
		return nil
	}
	var close decimal.Decimal
	var source string
	e := a.Tx.QueryRowContext(a.Ctx, `SELECT close,source FROM finance_prices WHERE listing=$1 AND basis='raw' AND day=$2::date AND quality IN ('observed','daily') AND actor IS NULL ORDER BY observed_at DESC,revision DESC LIMIT 1`, f.Symbol, f.Due).Scan(&close, &source)
	if errors.Is(e, sql.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	threshold, err := decimal.NewFromString(f.Threshold)
	if err != nil {
		return err
	}
	f.Outcome = "No"
	if close.GreaterThanOrEqual(threshold) {
		f.Outcome = "Yes"
	}
	f.Resolved = now
	f.Evidence = fmt.Sprintf("%s · %s · %s on %s", source, f.Symbol, close, f.Due)
	_, e = a.Save(x, *f)
	return e
}

func ForecastsWorkspace(a platform.AppRequest, op string, r *http.Request) (any, error) {
	if op == "weather" {
		return weatherpkg.CityWeather(a, r)
	}
	var c dailymodel.PlanCommand
	if e := platform.Decode(r, &c); e != nil {
		return nil, e
	}
	if e := dailymodel.PlanCheck(c); e != nil {
		return nil, e
	}
	now := time.Now().UTC()
	today := dailymodel.PlanDateStr(now)
	if !slices.Contains([]string{"Open", "Resolved", "Calibration", "Household"}, c.Tab) {
		c.Tab = "Open"
	}
	if c.Op != "" {
		x := platform.AppItem{Kind: "forecast", Audience: "private"}
		f := forecastEntry{}
		if c.Op != "new" {
			if c.ID == "" {
				return nil, platform.Missing
			}
			var err error
			x, err = a.Get(c.ID, true)
			if err != nil || x.Kind != "forecast" {
				return nil, platform.Missing
			}
			if x.Version != c.Version {
				return nil, dailymodel.PlanConflict
			}
			if err = json.Unmarshal(x.Data, &f); err != nil {
				return nil, err
			}
		}
		switch c.Op {
		case "new", "revise":
			chance := "50"
			title := "Make a forecast"
			controls := []platform.Fields{}
			if c.Op == "new" {
				controls = []platform.Fields{dailymodel.PlanInput("question", "What will happen?", "text", ""), dailymodel.PlanInput("topic", "Subject", "select", "Personal", forecastTopics...), dailymodel.PlanInput("due", "Evaluation day · UTC", "date", dailymodel.PlanDateStr(now.AddDate(0, 1, 0))), dailymodel.PlanInput("rule", "What counts as Yes?", "memo", ""), dailymodel.PlanInput("source", "Resolution source", "text", ""), dailymodel.PlanInput("scope", "Visibility", "select", "Private", "Private", "Household")}
			} else {
				title = f.Question
				if h := f.History[a.ID]; len(h) > 0 {
					chance = strconv.Itoa(h[len(h)-1].Chance)
				}
			}
			controls = append(controls, dailymodel.PlanInput("chance", "Probability of Yes · %", "number", chance), dailymodel.PlanInput("reason", "Reasoning · private until resolution in household rounds", "memo", ""))
			if c.Op == "new" {
				controls = append(controls, dailymodel.PlanInput("symbol", "Optional private auto-resolution · Markets code (US-AAPL)", "text", ""), dailymodel.PlanInput("threshold", "Yes if the day's last public price reaches or exceeds", "text", ""))
			}
			if c.Values == nil {
				return dailymodel.PlanEditor(title, controls...), nil
			}
			if c.Op == "new" {
				var err error
				f, err = ForecastRule(c.Values, now)
				if err != nil {
					return nil, err
				}
				if c.Values["scope"] == "Household" {
					x.Audience = "collaborative"
					c.Tab = "Household"
				} else {
					c.Tab = "Open"
				}
			}
			if e := ForecastRevise(&f, a.ID, c.Values, now); e != nil {
				return nil, e
			}
		case "resolve":
			if !x.Owned || f.Outcome != "" || f.Due > today {
				return nil, platform.Bad("Only the author can resolve a due forecast")
			}
			if c.Values == nil {
				return dailymodel.PlanEditor(f.Question, dailymodel.PlanInput("outcome", "Outcome", "select", "Yes", "Yes", "No", "Ambiguous"), dailymodel.PlanInput("evidence", "Evidence or explanation", "memo", "")), nil
			}
			if !slices.Contains([]string{"Yes", "No", "Ambiguous"}, c.Values["outcome"]) || c.Values["evidence"] == "" {
				return nil, platform.Bad("Specify the outcome and supporting evidence")
			}
			f.Outcome = c.Values["outcome"]
			f.Resolved = now
			f.Evidence = c.Values["evidence"]
			c.Tab = "Resolved"
		default:
			return nil, platform.Bad("Unknown forecast action")
		}
		if _, e := a.Save(x, f); e != nil {
			return nil, e
		}
	}
	people, e := dailymodel.PlanMembers(a)
	if e != nil {
		return nil, e
	}
	m, err := (&platform.Server{}).AppPolicy(a.Ctx, a.Tx, platform.AppSession{Member: a.Member, Session: a.Session, App: "markets"})
	if err != nil {
		return nil, err
	}
	p := dailymodel.PlanPage{Tab: c.Tab, Title: "Make uncertainty measurable", Sub: "Record a probability. Revisit the evidence. Learn from the result.", Empty: "Add a forecast to start your journal.", Actions: []dailymodel.PlanAction{{Label: "New forecast", Op: "new"}}}
	subjects := map[string]ForecastStats{}
	league := map[string]ForecastStats{}
	buckets := [10]ForecastStats{}
	horizons := map[string]ForecastStats{}
	var initial, revised ForecastStats
	total := ForecastStats{}
	var rows []platform.AppItem
	if e = dailymodel.PlanItems(a, "forecast", func(x platform.AppItem) error { rows = append(rows, x); return nil }); e != nil {
		return nil, e
	}
	open, due := 0, 0
	for _, x := range rows {
		var f forecastEntry
		if err = json.Unmarshal(x.Data, &f); err != nil {
			return nil, err
		}
		if m.Check() == nil {
			if err = forecastSettle(a, x, &f, now); err != nil {
				return nil, err
			}
		}
		shared := x.Audience == "collaborative"
		resolved := f.Outcome != ""
		h := f.History[a.ID]
		if len(h) > 0 {
			if !resolved {
				open++
				if f.Due <= today {
					due++
				}
			}
			n := h[len(h)-1].Chance
			total.Add(n, f.Outcome)
			_, band := ForecastHorizon(h[0].At, f.Due)
			q := horizons[band]
			q.Add(n, f.Outcome)
			horizons[band] = q
			if len(h) > 1 {
				initial.Add(h[0].Chance, f.Outcome)
				revised.Add(n, f.Outcome)
			}
			buckets[min(9, n/10)].Add(n, f.Outcome)
			s := subjects[f.Topic]
			s.Add(n, f.Outcome)
			subjects[f.Topic] = s
		}
		if shared && resolved {
			for id, hh := range f.History {
				if len(hh) > 0 {
					q := league[id]
					q.Add(hh[len(hh)-1].Chance, f.Outcome)
					league[id] = q
				}
			}
		}
		if c.Tab == "Calibration" || c.Tab == "Household" && !shared || c.Tab != "Household" && (len(h) == 0 || resolved != (c.Tab == "Resolved")) {
			continue
		}
		row := dailymodel.PlanCard{Title: f.Question, Tag: f.Topic, Detail: f.Due + " · " + f.Rule}
		if f.Source != "" {
			row.Detail += "\nSource · " + f.Source
		}
		if f.Symbol != "" {
			row.Detail += "\n" + f.Symbol + " closing price ≥ " + f.Threshold
		}
		if len(h) > 0 {
			n := h[len(h)-1].Chance
			days, _ := ForecastHorizon(h[0].At, f.Due)
			row.Tag = fmt.Sprintf("%d%% · %s · %d d horizon", n, f.Topic, days)
			if len(h) > 1 {
				row.Detail += fmt.Sprintf("\n%d revisions · %+d percentage points since entry", len(h)-1, n-h[0].Chance)
			}
			if resolved && (f.Outcome == "Yes" || f.Outcome == "No") {
				var score ForecastStats
				score.Add(n, f.Outcome)
				row.Detail += fmt.Sprintf("\nYour score · %.3f Brier", score.Brier)
			}
			row.Progress = dailymodel.PlanBar(n, 100)
		}
		label := "Forecasts"
		if resolved {
			label = f.Outcome
			row.Detail += "\n" + f.Resolved.Format(time.DateOnly) + " · " + f.Evidence
		} else if f.Due <= today {
			label = "Ready to resolve"
			if x.Owned {
				row.Actions = []dailymodel.PlanAction{{Label: "Resolve", Op: "resolve", ID: x.ID, Version: x.Version}}
			}
		} else {
			name := "Revise"
			if len(h) == 0 {
				name = "Join forecast"
			}
			row.Actions = []dailymodel.PlanAction{{Label: name, Op: "revise", ID: x.ID, Version: x.Version}}
		}
		if shared {
			row.Detail += fmt.Sprintf("\nHousehold · %d participating", len(f.History))
		}
		var log []string
		for person, revisions := range f.History {
			if person != a.ID && !resolved {
				continue
			}
			for _, v := range revisions {
				log = append(log, fmt.Sprintf("%s · %s · %d%% %s", v.At.Format("2006-01-02 15:04 UTC"), people[person], v.Chance, v.Reason))
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(log)))
		if len(log) > 0 {
			row.Detail += "\n" + strings.Join(log, "\n")
		}
		if f.Source != "" && dailymodel.PlanLink(f.Source) {
			row.Actions = append(row.Actions, dailymodel.PlanAction{Label: "Open source", Op: "link", Key: f.Source})
		}
		p.Add(label, row)
	}
	brier := "—"
	if total.Count > 0 {
		brier = fmt.Sprintf("%.3f", total.Brier/float64(total.Count))
	}
	p.Stats = []dailymodel.PlanCard{dailymodel.PlanStat("Open", open), dailymodel.PlanStat("Due", due), dailymodel.PlanStat("Scored", total.Count), dailymodel.PlanStat("Brier · lower is better", brier)}
	if c.Tab == "Calibration" {
		p.Title = "How closely do expectations match reality?"
		p.Sub = total.Summary() + " · The last prediction before closing is scored. Ambiguous outcomes are excluded."
		for i, b := range buckets {
			if b.Count > 0 {
				p.Add("Predicted versus observed", dailymodel.PlanCard{Title: fmt.Sprintf("%d–%d%%", i*10, min(100, i*10+9+i/9)), Detail: fmt.Sprintf("%.0f%% predicted · %.0f%% observed · %d results", float64(b.Chance)/float64(b.Count), 100*float64(b.Yes)/float64(b.Count), b.Count), Progress: dailymodel.PlanBar(b.Yes, b.Count)})
			}
		}
		for _, topic := range forecastTopics {
			if s := subjects[topic]; s.Count > 0 {
				p.Add("By subject", dailymodel.PlanCard{Title: topic, Detail: s.Summary()})
			}
		}
		for _, band := range []string{"Up to a week", "8–31 days", "32–90 days", "Over 90 days"} {
			if s := horizons[band]; s.Count > 0 {
				p.Add("By time horizon", dailymodel.PlanCard{Title: band, Detail: s.Summary()})
			}
		}
		if revised.Count > 0 {
			p.Add("Did revisions help?", dailymodel.PlanCard{Title: fmt.Sprintf("%.3f → %.3f", initial.Brier/float64(initial.Count), revised.Brier/float64(revised.Count)), Detail: fmt.Sprintf("Average Brier score before and after revising %d forecasts. Lower is better.", revised.Count)})
		}
		p.Empty = "Resolve a forecast to see your calibration."
	}
	if c.Tab == "Household" {
		p.Title = "Household predictions"
		p.Sub = "Join before the evaluation day. Individual entries are revealed at resolution."
		var board []string
		for id, q := range league {
			if q.Count > 0 {
				board = append(board, id)
			}
		}
		sort.Slice(board, func(i, j int) bool {
			x, y := league[board[i]], league[board[j]]
			return x.Brier/float64(x.Count) < y.Brier/float64(y.Count)
		})
		for _, k := range board {
			p.Add("Leaderboard · lowest mean Brier first", dailymodel.PlanCard{Title: people[k], Detail: league[k].Summary()})
		}
	}
	return p, nil
}

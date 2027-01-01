package model

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"lifeos/backend/internal/platform"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type PaperConfig struct {
	Name, Symbol, Mode string
	Lookback           int
	Cost, Expected     float64
	Start, End         string
}

type paperMark struct {
	Date                       string
	Price, Net, Reference, Fee float64
	Position                   int
	Replay                     bool
	Gap                        int
}

type PaperRun struct {
	ID, Created string
	Strategy    PaperConfig
	Marks       []paperMark
	Stopped     bool
}

type paperAccount struct {
	Version                   int
	Runs                      []PaperRun
	Checked, Success, Problem string
}

type CareerFix struct {
	Day   string             `json:"-"`
	Rates map[string]float64 `json:"-"`
}

func readFixes(body io.Reader) ([]CareerFix, error) {
	data, e := io.ReadAll(io.LimitReader(body, 8<<20))
	if e != nil {
		return nil, e
	}
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return nil, e
	}
	for _, file := range z.File {
		if !strings.HasSuffix(file.Name, ".csv") || file.UncompressedSize64 > 16<<20 {
			continue
		}
		f, e := file.Open()
		if e != nil {
			return nil, e
		}
		defer f.Close()
		r := csv.NewReader(io.LimitReader(f, 16<<20))
		r.FieldsPerRecord = -1
		header, e := r.Read()
		if e != nil {
			return nil, e
		}
		rows := []CareerFix{}
		for {
			record, e := r.Read()
			if e == io.EOF {
				break
			}
			if e != nil {
				return nil, e
			}
			if _, e := time.Parse(time.DateOnly, record[0]); e != nil {
				return nil, e
			}
			rates := map[string]float64{}
			for i, v := range record {
				if i >= len(header) || !paperSymbol(strings.TrimSpace(header[i])) {
					continue
				}
				p, e := strconv.ParseFloat(strings.TrimSpace(v), 64)
				if e == nil && p > 0 && p < 1e6 {
					rates[strings.TrimSpace(header[i])] = p
				}
			}
			rows = append(rows, CareerFix{record[0], rates})
		}
		slices.SortFunc(rows, func(a, b CareerFix) int { return strings.Compare(a.Day, b.Day) })
		if len(rows) > 500 {
			return rows, nil
		}
	}
	return nil, errors.New("reference rates unavailable")
}

func paperSymbol(s string) bool {
	return slices.Contains([]string{"USD", "GBP", "JPY", "CAD", "AUD", "SEK", "CHF"}, s)
}

func paperData(ctx context.Context) ([]CareerFix, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-hist.zip", nil)
	if e != nil {
		return nil, e
	}
	client := http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New("rates unavailable")
	}
	return readFixes(res.Body)
}

func (run *PaperRun) Advance(rows []CareerFix, now time.Time) bool {
	if run.Stopped {
		return false
	}
	c := run.Strategy
	prices := []float64{}
	previous := ""
	for _, fix := range rows {
		p := fix.Rates[c.Symbol]
		if p <= 0 || fix.Day <= previous {
			continue
		}
		previous = fix.Day
		n := len(prices)
		prices = append(prices, p)
		if n <= c.Lookback || fix.Day < run.Created[:10] || (len(run.Marks) == 0 && fix.Day == run.Created[:10]) {
			continue
		}
		last := paperMark{Price: p, Net: 10000, Reference: 10000}
		if len(run.Marks) > 0 {
			last = run.Marks[len(run.Marks)-1]
			if fix.Day <= last.Date {
				continue
			}
		}
		window := prices[n-c.Lookback : n]
		avg := 0.0
		for _, v := range window {
			avg += v
		}
		avg /= float64(c.Lookback)
		position := 0
		signal := prices[n-1]
		if c.Mode == "hold" || c.Mode == "trend" && signal > avg || c.Mode == "revert" && signal < avg {
			position = 1
		}
		if c.Mode == "breakout" {
			prev := prices[n-c.Lookback-1 : n-1]
			position = last.Position
			if signal > slices.Max(prev) {
				position = 1
			} else if signal < slices.Min(prev) {
				position = 0
			}
		}
		gross := last.Net * (1 + float64(last.Position)*(p/last.Price-1))
		fee := gross * math.Abs(float64(position-last.Position)) * c.Cost / 10000
		gap := 0
		if last.Date != "" {
			a, _ := time.Parse(time.DateOnly, last.Date)
			b, _ := time.Parse(time.DateOnly, fix.Day)
			gap = int(b.Sub(a)/(24*time.Hour)) - 1
		}
		run.Marks = append(run.Marks, paperMark{fix.Day, p, gross - fee, last.Reference * p / last.Price, fee, position, fix.Day < now.UTC().Format(time.DateOnly), gap})
		// Archive a multi-year run intact before the account hits its storage limit.
		if len(run.Marks) >= 720 {
			run.Stopped = true
			break
		}
	}
	return previous != ""
}

func paperState(a platform.AppRequest, write bool) (platform.AppItem, paperAccount, error) {
	x, e := CareerRow(a, "incubator", write)
	p := paperAccount{Runs: []PaperRun{}}
	if e == nil && x.Version > 0 {
		e = json.Unmarshal(x.Data, &p)
	}
	p.Version = x.Version
	return x, p, e
}

func CareerIncubation(a platform.AppRequest, in CareerInput) (any, error) {
	x, p, e := paperState(a, in.Key != "")
	if e != nil {
		return nil, e
	}
	if in.Key == "" {
		return p, nil
	}
	if p.Version != in.Version {
		return nil, platform.Problem{Code: 409, Text: "Refresh portfolios before changing a run."}
	}
	switch in.Key {
	case "start":
		var c PaperConfig
		if len(p.Runs) >= 6 {
			return nil, platform.Bad("Six saved portfolios are available per account.")
		}
		if in.Content == nil || json.Unmarshal([]byte(*in.Content), &c) != nil || len(c.Name) > 120 || !paperSymbol(c.Symbol) || c.Lookback < 2 || c.Lookback > 500 || c.Cost < 0 || c.Cost > 500 || !slices.Contains([]string{"trend", "revert", "hold", "breakout"}, c.Mode) {
			return nil, platform.Bad("Check your strategy parameters.")
		}
		p.Runs = append(p.Runs, PaperRun{ID: platform.RandomID(), Created: time.Now().UTC().Format(time.RFC3339), Strategy: c, Marks: []paperMark{}})
	case "stop":
		found := false
		for i, r := range p.Runs {
			if r.ID == in.ID {
				p.Runs[i].Stopped = true
				found = true
			}
		}
		if !found {
			return nil, platform.Missing
		}
	default:
		return nil, platform.Bad("Unknown portfolio operation.")
	}
	x, e = a.Save(x, p)
	p.Version = x.Version
	return p, e
}

func CareerWorker(s *platform.Server, ctx context.Context) {
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			paperTick(s, ctx)
			timer.Reset(45 * time.Minute)
		}
	}
}

func paperTick(s *platform.Server, ctx context.Context) {
	rows, e := s.Db.QueryContext(ctx, `SELECT i.owner FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active LEFT JOIN lifeos_access l ON l.member=m.id LEFT JOIN lifeos_app_policy p ON p.member=m.id AND p.app='careers' WHERE i.app='careers' AND i.kind='incubator' AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false)))`)
	if e != nil {
		return
	}
	var owners []string
	for rows.Next() {
		var owner string
		if rows.Scan(&owner) == nil {
			owners = append(owners, owner)
		}
	}
	rows.Close()
	if len(owners) == 0 {
		return
	}
	data, err := paperData(ctx)
	for _, owner := range owners {
		tx, e := s.Db.BeginTx(ctx, nil)
		if e != nil {
			return
		}
		a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: platform.Member{ID: owner}, App: "careers", Allowed: true}}
		x, p, e := paperState(a, true)
		if e != nil || !slices.ContainsFunc(p.Runs, func(r PaperRun) bool { return !r.Stopped }) {
			tx.Rollback()
			continue
		}
		now := time.Now().UTC()
		p.Checked = now.Format(time.RFC3339)
		if err != nil {
			p.Problem = "ECB unavailable. The next check will reconstruct missed dates."
		} else {
			p.Problem = ""
			for i := range p.Runs {
				p.Runs[i].Advance(data, now)
			}
			p.Success = p.Checked
			if data[len(data)-1].Day < now.AddDate(0, 0, -4).Format(time.DateOnly) {
				p.Problem = "The most recent fixing is over four days old."
			}
		}
		if _, e = a.Save(x, p); e == nil {
			tx.Commit()
		} else {
			tx.Rollback()
		}
	}
}

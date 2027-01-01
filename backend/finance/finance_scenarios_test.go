package finance

import (
	dailymodel "lifeos/backend/daily/model"
	financemodel "lifeos/backend/finance/model"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	projectsmodel "lifeos/backend/projects/model"
	systemmodel "lifeos/backend/system/model"
	"strings"
	"testing"
	"time"
)

func TestScenarioConservesPrincipal(t *testing.T) {
	v := map[string]string{"debt": "1200", "cash": "2400", "years": "1", "pay": "50", "extra": "50"}
	got, err := financemodel.ProjectCashFlows(financemodel.ScenarioInput{Start: 1200, Values: v}, "EGP")
	if err != nil {
		t.Fatal(err)
	}
	rows := got["rows"].([]platform.Fields)
	if rows[0]["baseline"] != "1200.00" || rows[0]["scenario"] != "1200.00" || rows[2]["baseline"] != "1800.00" || rows[2]["scenario"] != "1200.00" || rows[5]["scenario"] != "Month 12" || rows[16]["baseline"] != "600.00" {
		t.Fatal(rows)
	}
	if rows[13]["scenario"] != "Missing USD rate" || rows[14]["scenario"] != "Missing unit price" {
		t.Fatal("A missing quote became a projected value")
	}
}

func TestScenarioAttributesPriceCurrencyAndCash(t *testing.T) {
	v := map[string]string{"years": "1", "principal": "1000", "gain": "10", "foreign": "50", "newFx": "20", "usd": "50", "gold": "100", "cost": "60", "income": "100", "lost": "1", "expense": "50"}
	got, err := financemodel.ProjectCashFlows(financemodel.ScenarioInput{Start: 1000, Values: v}, "EGP")
	if err != nil {
		t.Fatal(err)
	}
	rows := got["rows"].([]platform.Fields)
	if rows[0]["baseline"] != "1700.00" || rows[0]["scenario"] != "1650.00" || rows[10]["scenario"] != "100.00" || rows[11]["scenario"] != "110.00" || rows[13]["scenario"] != "27.50" || rows[14]["scenario"] != "16.50" {
		t.Fatal(rows)
	}
	for _, bad := range []string{"NaN", "0", "1.1", "-1", "10000"} {
		v["years"] = bad
		if _, e := financemodel.ProjectCashFlows(financemodel.ScenarioInput{Values: v}, "EGP"); e == nil {
			t.Fatal(bad)
		}
	}
}

func TestChartRollupKeepsSourceGaps(t *testing.T) {
	l := marketsmodel.Listing{Venue: "US", Zone: "America/New_York"}
	data := []marketsmodel.HistoryPoint{
		{Date: "2025-06-02", Open: "5", Low: "4", High: "7", Close: "6", Volume: "20", Source: "A"},
		{Date: "2025-06-03", Open: "6", Low: "3", High: "9", Close: "7", Volume: "35", Source: "A"},
		{Date: "2025-06-09", Open: "7", Low: "6", High: "7", Close: "6", Source: "A"},
	}
	now := time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)
	got := marketsmodel.RollupMarketSessions(data, l, "week", now)
	if len(got) != 2 || got[0].Open != "5" || got[0].Low != "3" || got[0].High != "9" || got[0].Close != "7" || got[0].Volume != "55" || got[0].Date != "2025-06-03" {
		t.Fatal(got)
	}
	got = marketsmodel.RollupMarketSessions(data, l, "month", now)
	if len(got) != 1 || got[0].Volume != "" {
		t.Fatal(got)
	}
	data[1].Source = "B"
	got = marketsmodel.RollupMarketSessions(data, l, "week", now)
	if got[0].Open != "" || got[0].High != "" || got[0].Source != "Multiple sources" {
		t.Fatal(got)
	}
}

func TestMarketDecisionCalibration(t *testing.T) {
	yes, no, a, b := true, false, 9., 3.
	out := systemmodel.DecisionStats([]systemmodel.MarketDecision{{Correct: &yes, Confidence: 99, Approach: "Growth", Actual: &a, Comparison: &b}, {Correct: &no, Confidence: 100, Approach: "Growth"}, {Approach: "Ignored", Confidence: 99}})
	if len(out) != 2 || !strings.Contains(out[0], "90–100%") || !strings.Contains(out[1], "1/2 correct") || !strings.Contains(out[1], "+6.00 pp") {
		t.Fatal(out)
	}
	l := marketsmodel.Listing{Ticker: "ABCD", Name: "A Long Company"}
	if !marketsmodel.MarketMention(l, "Notes on (ABCD)") || marketsmodel.MarketMention(l, "XABCDX") {
		t.Fatal("Bad ticker token match")
	}
}

func TestProjectFilesAndReview(t *testing.T) {
	for _, name := range []string{".env.txt", "../doc.pdf", "warning.ps1", "a.xls.exe", "C:\\a.jpg", "a\u202Etxt.pdf"} {
		if projectsmodel.ProjectFileName(name) {
			t.Fatal(name)
		}
	}
	if !projectsmodel.ProjectFileName("Meeting notes.pdf") {
		t.Fatal("valid file rejected")
	}
	p := projectsmodel.ProjectNew()
	task := projectsmodel.ProjectTaskNew("Review task")
	task.Reviewer = "partner"
	p.Tasks = append(p.Tasks, task)
	if p.Stage(&p.Tasks[0], "Review") != nil || p.Stage(&p.Tasks[0], "Done") == nil || p.Tasks[0].Stage != "Review" {
		t.Fatal("approval bypass")
	}
}

func TestForecastThresholdSyntax(t *testing.T) {
	now := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	v := dailymodel.PlanValues{"question": "Is the threshold met?", "rule": "Last public price", "due": "2025-02-01", "topic": "Markets", "symbol": "metals-gold21k", "threshold": "123.0000000000000001"}
	f, e := marketsmodel.ForecastRule(v, now)
	if e != nil || f.Symbol != "METALS-gold21K" || f.Threshold != v["threshold"] {
		t.Fatal(f, e)
	}
	for _, bad := range []string{"-8", "1e99", "NaN", "0"} {
		v["threshold"] = bad
		if _, e = marketsmodel.ForecastRule(v, now); e == nil {
			t.Fatal(bad)
		}
	}
}

package markets

import (
	"context"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	worklabmodel "lifeos/backend/worklab/model"
	"os"
	"slices"
	"time"
)

func recentEGX(ctx context.Context, l marketsmodel.Listing, q worklabmodel.QuantSpec) ([]marketsmodel.HistoryPoint, string) {
	key := os.Getenv("EGX_API_KEY")
	if key == "" {
		return nil, "EGX history needs a configured server feed. You can use your own daily CSV."
	}
	now := time.Now()
	zone, e := time.LoadLocation(l.Zone)
	if e != nil {
		return nil, "Exchange clock unavailable."
	}
	to := now.In(zone).AddDate(0, 0, -1)
	if q.To != "" && q.To < to.Format(time.DateOnly) {
		to, _ = time.ParseInLocation(time.DateOnly, q.To, zone)
	}
	id := l.ISIN + "/" + to.Format(time.DateOnly) + "/" + q.Basis
	marketsmodel.LiveCharts.Lock()
	v, ok := marketsmodel.LiveCharts.Cache[id]
	if ok && now.Before(v.Expires) {
		marketsmodel.LiveCharts.Unlock()
		return slices.Clone(v.Data), ""
	}
	if now.Before(marketsmodel.LiveCharts.Resume) {
		marketsmodel.LiveCharts.Unlock()
		return nil, "The EGX feed is cooling down. Retry shortly."
	}
	marketsmodel.LiveCharts.Resume = now.Add(2 * time.Second)
	marketsmodel.LiveCharts.Unlock()
	f := marketsmodel.Feed{Client: marketsmodel.StockClient, EgxKey: key}
	limited, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	raw, e := f.EgxTool(limited, "get_price_history", platform.Fields{"symbol": l.ISIN, "from": to.AddDate(0, -18, 0).Format(time.DateOnly), "to": to.Format(time.DateOnly), "series": q.Basis})
	if e == marketsmodel.ErrBackoff {
		marketsmodel.LiveCharts.Lock()
		marketsmodel.LiveCharts.Resume = time.Now().Add(time.Minute)
		marketsmodel.LiveCharts.Unlock()
	}
	if e != nil {
		return nil, "EGX history is temporarily unavailable. Try again or attach a CSV."
	}
	bars, e := marketsmodel.VerifiedEGXBars(raw, l, q.Basis, now)
	if e != nil {
		return nil, "No verified candles returned. Try the other price basis or use a CSV."
	}
	marketsmodel.LiveCharts.Lock()
	if len(marketsmodel.LiveCharts.Cache) >= 96 {
		for k := range marketsmodel.LiveCharts.Cache {
			delete(marketsmodel.LiveCharts.Cache, k)
			break
		}
	}
	marketsmodel.LiveCharts.Cache[id] = marketsmodel.ChartCache{Data: slices.Clone(bars), Expires: now.Add(15 * time.Minute)}
	marketsmodel.LiveCharts.Unlock()
	return bars, ""
}

func FillMarketChart(a platform.AppRequest, l marketsmodel.Listing, q worklabmodel.QuantSpec, out map[string]any) error {
	if q.CSV != "" {
		return nil
	}
	prices := []marketsmodel.Listing{l}
	if e := marketsmodel.LatestQuotes(a.Ctx, a.Tx, "", prices); e != nil {
		return e
	}
	out["instrument"] = prices[0]
	bars := out["items"].([]marketsmodel.HistoryPoint)
	if l.Venue == "EGX" && (len(bars) < 2 || q.Interval == "day" && (len(bars) < 120 || bars[len(bars)-1].Open == "")) {
		data, msg := recentEGX(a.Ctx, l, q)
		data = slices.DeleteFunc(data, func(p marketsmodel.HistoryPoint) bool {
			return q.From != "" && p.Date < q.From || q.To != "" && p.Date > q.To
		})
		data = marketsmodel.RollupMarketSessions(data, l, q.Interval, time.Now())
		if len(data) > len(bars) || len(data) >= 2 && bars[len(bars)-1].Open == "" && data[len(data)-1].Date >= bars[len(bars)-1].Date {
			bars = data
			out["items"] = bars
			if !marketsmodel.ArchiveQuotes("EGX") {
				out["viewOnly"] = true
				if q.Save {
					return platform.Bad("This EGX feed is view-only. Use an authorized CSV to save experiments.")
				}
			}
		} else if msg != "" {
			out["historyNotice"] = msg
		}
	}
	if q.Basis == "raw" && (len(bars) < 2 || len(bars) < 30 && bars[len(bars)-1].Open == "") && l.Kind == "stock" && l.Venue != "EGX" {
		data, msg := marketsmodel.SampleHistory(a.Ctx, l)
		data = slices.DeleteFunc(data, func(p marketsmodel.HistoryPoint) bool {
			return q.From != "" && p.Date < q.From || q.To != "" && p.Date > q.To
		})
		data = marketsmodel.RollupMarketSessions(data, l, q.Interval, time.Now())
		if len(data) > len(bars) && (len(bars) < 2 || data[len(data)-1].Date >= bars[len(bars)-1].Date) {
			out["items"] = data
			bars = data
			out["viewOnly"] = true
			if q.Save {
				return platform.Bad("Display-only sample. Attach your own CSV to save this experiment.")
			}
			if dataset, _, _ := marketsmodel.SampleCode(l); dataset == "global" {
				out["historyNotice"] = "Indicative CFD bid prices from SWFX. Exchange trades and volume are unavailable for this sample."
			}
		} else if msg != "" && len(bars) < 2 {
			out["historyNotice"] = msg
		}
	}
	if len(bars) < 2 && out["historyNotice"] == nil {
		if q.Interval != "day" || q.From != "" || q.To != "" {
			out["historyNotice"] = "This window has fewer than two observations. Widen the dates or use daily prices."
		} else if q.Basis == "adjusted" {
			out["historyNotice"] = "Adjusted prices unavailable. Switch to raw or attach an adjusted CSV."
		} else {
			out["historyNotice"] = "A quote is a single observation. Load daily prices or attach your own CSV to see a trend."
		}
	}
	return nil
}

package markets

import (
	"context"
	"encoding/json"
	"fmt"
	"lifeos/backend/activity"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	systemmodel "lifeos/backend/system/model"
	"time"
)

func marketStudioCheck(s *platform.Server, ctx context.Context) error {
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	rows, e := tx.QueryContext(ctx, `SELECT i.owner,i.id,i.payload FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=m.id LEFT JOIN lifeos_app_policy p ON p.member=m.id AND p.app='markets'
 WHERE i.app='markets' AND i.kind='studio-signals' AND i.audience='private' AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false)))`)
	if e != nil {
		return e
	}
	defer rows.Close()
	type check struct {
		owner string
		rule  marketsmodel.StudioItem
	}
	var checks []check
	for rows.Next() {
		var owner, id string
		var raw []byte
		if e = rows.Scan(&owner, &id, &raw); e != nil {
			return e
		}
		decoded, err := platform.AppSeal("markets", owner, "item/"+id+"/studio-signals", raw, false)
		if err != nil {
			return err
		}
		var rules []marketsmodel.StudioItem
		if err = json.Unmarshal(decoded, &rules); err != nil {
			return err
		}
		for _, v := range rules {
			if v.Kind == "alert" || v.Kind == "event" {
				checks = append(checks, check{owner, v})
			}
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	series := map[string][]marketsmodel.StudioBar{}
	for _, check := range checks {
		a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{App: "markets", Member: platform.Member{ID: check.owner}}}
		rule := check.rule
		if rule.Kind == "event" {
			_, loc := systemmodel.MemberLocalTime(a)
			if rule.Date == dailymodel.LifeKey(time.Now().In(loc)) {
				if e = activity.Notice(a, "market-event", rule.ID); e != nil {
					return e
				}
			}
			continue
		}
		data, ok := series[rule.Symbol]
		if !ok {
			data, e = marketsmodel.StudioBars(a, rule.Symbol)
			if e != nil {
				return e
			}
			series[rule.Symbol] = data
		}
		if marketsmodel.StudioTrigger(rule, data) {
			if e = activity.Notice(a, "market-signal", fmt.Sprint(rule.ID, "/", data[len(data)-1].Date)); e != nil {
				return e
			}
		}
	}
	return tx.Commit()
}

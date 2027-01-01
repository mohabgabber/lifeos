package markets

import (
	financeservice "lifeos/backend/finance/service"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	"net/http"
)

func BackfillRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	const route = marketsmodel.FinanceRoot + "instruments/{id}/backfills"
	register("GET "+route, platform.BindEndpoint(s, backfillRequest))
	register("POST "+route, platform.BindEndpoint(s, backfillRequest))
	register("POST "+route+"/{job}", platform.BindEndpoint(s, backfillRequest))
}

func backfillRequest(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	write := r.Method == http.MethodPost
	st, err := financeservice.LoadState(ctx, tx, r, write)
	if err != nil {
		return nil, err
	}
	manage := st.Me.Role == "owner"
	if write && !manage {
		return nil, platform.Forbidden
	}
	l, ok := marketsmodel.Identify(r.PathValue("id"), st.Currency)
	if !ok {
		return nil, platform.Missing
	}
	c := marketsmodel.ConfiguredBackfill()
	if l.Venue == "FX" && c.Blocked("FX") != "" {
		c = marketsmodel.BlendedHistory()
	}
	if write {
		if err = marketsmodel.ManageBackfill(tx, r, c, l, st.Me.ID); err != nil {
			return nil, err
		}
	}
	out := marketsmodel.BackfillStatus{CanManage: manage, Reason: c.Blocked(l.Venue), Jobs: []marketsmodel.BackfillSummary{}}
	out.Enabled = out.Reason == ""
	if out.Enabled {
		out.Source, out.DailyLimit = c.Source, c.Limit
		if manage {
			out.Used, out.NextAt, err = marketsmodel.BackfillQuota(ctx, tx, c)
			if err != nil {
				return nil, err
			}
		}
	}
	if manage {
		out.Jobs, err = marketsmodel.ListBackfills(ctx, tx, st.Me.ID, l.ID)
		if err != nil {
			return nil, err
		}
	}
	return out, tx.Commit()
}

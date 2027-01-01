package packages

import (
	"context"
	"database/sql"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	"net/http"
	"regexp"
	"strings"
)

var packagePeer = regexp.MustCompile("^[A-Za-z0-9_-]{8,128}$")

var templateAmount = regexp.MustCompile("^[0-9]{1,12}([.][0-9]{1,2})?$")

type FinanceTemplate struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Amount   string `json:"amount"`
	Category string `json:"category"`
}

func (f FinanceTemplate) Valid() bool {
	return (f.Kind == "expense" || f.Kind == "income") && len(f.Name) <= 120 && strings.TrimSpace(f.Name) != "" && len(f.Category) <= 60 && templateAmount.MatchString(f.Amount) && strings.Trim(f.Amount, "0.") != ""
}

// Finance and Cinema have independent access policies that predate registerApp.
func packageSession(s *platform.Server, ctx context.Context, tx *sql.Tx, r *http.Request, app string) (platform.AppSession, error) {
	if app != "finance" && app != "cinema" {
		return s.AppSession(ctx, tx, r, app)
	}
	a := platform.AppSession{App: app, Session: platform.SessionDigest(r)}
	var e error
	if app == "finance" {
		a.Member, e = platform.Who(ctx, tx, r)
		if e == platform.FinanceLocked {
			a.Locked = true
			a.Member, e = platform.SessionMember(ctx, tx, r)
		}
		if e != nil {
			return a, e
		}
		a.Allowed = true
	} else {
		c, err := cinemamodel.CinemaMember(ctx, tx, r)
		if err != nil {
			return a, err
		}
		a.Member = c.Member
		a.Locked = c.Locked
		a.Allowed = c.Enabled && !c.Restricted && c.Age >= 18
		a.CinemaAge = c.Age
	}
	e = tx.QueryRowContext(ctx, "SELECT least(s.expires,coalesce((SELECT expires FROM lifeos_app_grant WHERE session_key=s.digest AND member=s.member AND app=$2),s.expires)) FROM sessions s WHERE s.digest=$1 AND s.expires>clock_timestamp()", a.Session, app).Scan(&a.Until)
	return a, e
}

func ExtraPackageRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	for _, route := range []string{"finance/access", "finance/package", "cinema/package", "finance/templates"} {
		register("POST /api/v1/"+route, func(_ http.ResponseWriter, r *http.Request) (any, error) {
			app, op, _ := strings.Cut(route, "/")
			ctx := r.Context()
			tx, e := s.Db.BeginTx(ctx, nil)
			if e != nil {
				return nil, e
			}
			defer tx.Rollback()
			grant, e := packageSession(s, ctx, tx, r, app)
			if e != nil {
				return nil, e
			}
			if op == "access" {
				return platform.Fields{"locked": grant.Locked}, nil
			}
			if e = grant.Check(); e != nil {
				return nil, e
			}
			a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: grant}
			var out any
			if op == "templates" {
				var req struct{ Remove string }
				if e = platform.Decode(r, &req); e != nil {
					return nil, e
				}
				if req.Remove != "" {
					x, err := a.Get(req.Remove, true)
					if err != nil || !x.Owned || x.Kind != "template" {
						return nil, platform.Missing
					}
					if e = a.Erase(x.ID, x.Version); e != nil {
						return nil, e
					}
				}
				rows, err := tx.QueryContext(ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind='template' ORDER BY i.changed DESC LIMIT 500", app, a.ID)
				if err != nil {
					return nil, err
				}
				items := []platform.Fields{}
				for rows.Next() {
					x, err := a.ReadItem(rows)
					if err != nil {
						rows.Close()
						return nil, err
					}
					items = append(items, platform.Fields{"id": x.ID, "data": x.Data})
				}
				rows.Close()
				if e = rows.Err(); e != nil {
					return nil, e
				}
				out = platform.Fields{"items": items}
			} else {
				out, e = ImportRecords(a, r)
				if e != nil {
					return nil, e
				}
			}
			if e = a.Check(); e != nil {
				return nil, e
			}
			return out, tx.Commit()
		})
	}
}

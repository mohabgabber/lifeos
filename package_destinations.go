package main

import (
	"context"
	"database/sql"
	"net/http"
	"regexp"
	"strings"
)

var packagePeer = regexp.MustCompile("^[A-Za-z0-9_-]{8,128}$")
var templateAmount = regexp.MustCompile("^[0-9]{1,12}([.][0-9]{1,2})?$")

type financeTemplate struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Amount   string `json:"amount"`
	Category string `json:"category"`
}

func (f financeTemplate) valid() bool {
	return (f.Kind == "expense" || f.Kind == "income") && len(f.Name) <= 120 && strings.TrimSpace(f.Name) != "" && len(f.Category) <= 60 && templateAmount.MatchString(f.Amount) && strings.Trim(f.Amount, "0.") != ""
}

// Finance and Cinema have independent access policies that predate registerApp.
func (s *server) packageSession(ctx context.Context, tx *sql.Tx, r *http.Request, app string) (appSession, error) {
	if app != "finance" && app != "cinema" {
		return s.appSession(ctx, tx, r, app)
	}
	a := appSession{App: app, Session: sessionDigest(r)}
	var e error
	if app == "finance" {
		a.member, e = who(ctx, tx, r)
		if e == financeLocked {
			a.Locked = true
			a.member, e = sessionMember(ctx, tx, r)
		}
		if e != nil {
			return a, e
		}
		a.Allowed = true
	} else {
		c, err := cinemaMember(ctx, tx, r)
		if err != nil {
			return a, err
		}
		a.member = c.member
		a.Locked = c.locked
		a.Allowed = c.enabled && !c.Restricted && c.age >= 18
		a.CinemaAge = c.age
	}
	e = tx.QueryRowContext(ctx, "SELECT least(s.expires,coalesce((SELECT expires FROM lifeos_app_grant WHERE session_key=s.digest AND member=s.member AND app=$2),s.expires)) FROM sessions s WHERE s.digest=$1 AND s.expires>clock_timestamp()", a.Session, app).Scan(&a.Until)
	return a, e
}
func (s *server) extraPackageRoutes(register func(string, endpoint)) {
	for _, route := range []string{"finance/access", "finance/package", "cinema/package", "finance/templates"} {
		register("POST /api/v1/"+route, func(_ http.ResponseWriter, r *http.Request) (any, error) {
			app, op, _ := strings.Cut(route, "/")
			ctx := r.Context()
			tx, e := s.db.BeginTx(ctx, nil)
			if e != nil {
				return nil, e
			}
			defer tx.Rollback()
			grant, e := s.packageSession(ctx, tx, r, app)
			if e != nil {
				return nil, e
			}
			if op == "access" {
				return fields{"locked": grant.Locked}, nil
			}
			if e = grant.check(); e != nil {
				return nil, e
			}
			a := appRequest{ctx, tx, grant}
			var out any
			if op == "templates" {
				var req struct{ Remove string }
				if e = decode(r, &req); e != nil {
					return nil, e
				}
				if req.Remove != "" {
					x, err := a.get(req.Remove, true)
					if err != nil || !x.Owned || x.Kind != "template" {
						return nil, missing
					}
					if e = a.erase(x.ID, x.Version); e != nil {
						return nil, e
					}
				}
				rows, err := tx.QueryContext(ctx, appItemQuery+" AND i.owner=$2 AND i.kind='template' ORDER BY i.changed DESC LIMIT 500", app, a.ID)
				if err != nil {
					return nil, err
				}
				items := []fields{}
				for rows.Next() {
					x, err := a.readItem(rows)
					if err != nil {
						rows.Close()
						return nil, err
					}
					items = append(items, fields{"id": x.ID, "data": x.Data})
				}
				rows.Close()
				if e = rows.Err(); e != nil {
					return nil, e
				}
				out = fields{"items": items}
			} else {
				out, e = importRecords(a, r)
				if e != nil {
					return nil, e
				}
			}
			if e = a.check(); e != nil {
				return nil, e
			}
			return out, tx.Commit()
		})
	}
}

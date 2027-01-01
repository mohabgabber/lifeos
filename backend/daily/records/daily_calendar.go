package records

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// Validate the URL before storing it. The fetcher additionally pins the
// resolved public IP on each connection and repeats its checks on redirects.
func PrivateCalendarURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if len(u) >= 9 && strings.EqualFold(u[:9], "webcal://") {
		u = "https://" + u[9:]
	}
	parsed, err := musicmodel.PodcastURL(u)
	invalid := platform.Bad("Use a private HTTPS or webcal calendar link")
	if err != nil {
		return "", invalid
	}
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	if strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") || host == "localhost" {
		return "", invalid
	}
	if ip, e := netip.ParseAddr(host); e == nil && !mediamodel.PublicMediaIP(ip) {
		return "", invalid
	}
	return u, nil
}

func DailyCalendarAPI(a platform.AppRequest, r *http.Request) (any, error) {
	var input struct {
		ID, URL, Name, Zone string
		Version             int
	}
	if err := platform.Decode(r, &input); err != nil {
		return nil, err
	}
	if input.ID != "" {
		x, err := a.Get(input.ID, true)
		if err != nil || !x.Owned || x.Kind != "subscription" {
			return nil, platform.Missing
		}
		return platform.Fields{}, a.Erase(x.ID, input.Version)
	}
	u, err := PrivateCalendarURL(input.URL)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(input.Name)
	if len(name) == 0 || len(name) > 120 {
		return nil, platform.Bad("Choose a short calendar name")
	}
	if _, err := time.LoadLocation(input.Zone); err != nil || input.Zone == "" || input.Zone == "Local" {
		return nil, platform.Bad("Choose a calendar time zone")
	}
	x, err := a.Personal("subscription", platform.Digest(u))
	if err != nil {
		return nil, err
	}
	if x.Version > 0 {
		return nil, platform.Bad("That calendar is already connected")
	}
	x.Parent = ""
	cfg := dailymodel.CalendarSubscription{URL: u, Name: name, Zone: input.Zone}
	events, err := fetchCalendar(a.Ctx, cfg)
	if err != nil {
		return nil, platform.Bad("Could not read this calendar. Check its private link and recurrence format.")
	}
	cfg.Events = events
	cfg.Checked = time.Now().UnixMilli()
	if data, e := json.Marshal(cfg); e != nil || len(data) > 1<<20 {
		return nil, platform.Bad("This subscription has too many events in the current window")
	}
	_, err = a.Save(x, cfg)
	return platform.Fields{}, err
}

func AppendSubscriptions(a platform.AppRequest, out platform.Fields, all *[]platform.AppItem, records *[]DailyRecord) error {
	sources := []platform.Fields{}
	cursor := ""
	for {
		items, next, err := a.Items([]string{"subscription"}, cursor)
		if err != nil {
			return err
		}
		for _, x := range items {
			if !x.Owned {
				continue
			}
			var c dailymodel.CalendarSubscription
			if err = json.Unmarshal(x.Data, &c); err != nil {
				return err
			}
			sources = append(sources, platform.Fields{"id": x.ID, "version": x.Version, "name": c.Name, "checked": c.Checked, "failed": c.Failed, "count": len(c.Events)})
			for _, event := range c.Events {
				v := DailyRecord{Kind: "event", Title: event.Title, Source: "Subscribed calendar", Category: c.Name, Zone: c.Zone, Start: event.Start, End: event.End, Repeat: "none"}
				raw, err := json.Marshal(v)
				if err != nil {
					return err
				}
				*records = append(*records, v)
				*all = append(*all, platform.AppItem{ID: platform.Digest(x.ID + event.ID), Kind: "event", Version: x.Version, Audience: "private", Created: x.Created, Changed: x.Changed, Data: raw})
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	out["calendars"] = sources
	return nil
}

func fetchCalendar(ctx context.Context, c dailymodel.CalendarSubscription) ([]dailymodel.SubscriptionEvent, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var events []dailymodel.SubscriptionEvent
	err := musicservice.PodcastRead(ctx, musicmodel.PodcastOrigin{URL: c.URL}, http.Header{"Accept": {"text/calendar"}, "User-Agent": {"LifeOS Calendar"}}, func(res *http.Response) error {
		if res.StatusCode != 200 {
			return errors.New("calendar unavailable")
		}
		const limit = 8 << 20
		raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
		if err != nil || len(raw) > limit {
			return errors.New("invalid response")
		}
		events, err = dailymodel.ParseSubscription(ctx, raw, c.Zone, time.Now())
		return err
	})
	return events, err
}

// Refresh outside SQL transactions. Revision matching prevents a slow request
// from recreating an unsubscribed calendar or replacing a newer refresh.
func CalendarWorker(s *platform.Server, ctx context.Context) {
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if refreshSubscription(s, ctx) {
			timer.Reset(time.Second)
		} else {
			timer.Reset(time.Minute)
		}
	}
}

func refreshSubscription(s *platform.Server, ctx context.Context) bool {
	var owner, id string
	err := s.Db.QueryRowContext(ctx, `SELECT i.owner,i.id FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=i.owner
 LEFT JOIN lifeos_app_policy p ON p.member=i.owner AND p.app=i.app
 WHERE i.app='daily' AND i.kind='subscription' AND i.changed<now()-interval '1 hour'
 AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false))) ORDER BY i.changed LIMIT 1`).Scan(&owner, &id)
	if err != nil {
		return false
	}
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return false
	}
	a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: platform.Member{ID: owner}, App: "daily"}}
	x, err := a.Get(id, false)
	tx.Rollback()
	var c dailymodel.CalendarSubscription
	if err != nil || !x.Owned || x.Kind != "subscription" || json.Unmarshal(x.Data, &c) != nil {
		return false
	}
	events, err := fetchCalendar(ctx, c)
	c.Failed = err != nil
	if !c.Failed {
		candidate := c
		candidate.Events = events
		if data, e := json.Marshal(candidate); e != nil || len(data) > 1<<20 {
			c.Failed = true
		} else {
			c.Events = events
			c.Checked = time.Now().UnixMilli()
		}
	}
	tx, err = s.Db.BeginTx(ctx, nil)
	if err != nil {
		return false
	}
	defer tx.Rollback()
	a.Tx = tx
	if _, err = a.Save(x, c); err != nil {
		return false
	}
	return tx.Commit() == nil
}

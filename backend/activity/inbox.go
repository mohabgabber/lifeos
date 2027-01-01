package activity

import (
	"encoding/json"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	profilemodel "lifeos/backend/profile/model"
	"net/http"
	"slices"
	"strings"
	"time"
)

// No titles, amounts or filenames in the cross-app feed. A notice can only
// point to an app's entry gate and cannot carry an arbitrary URL or action.
const InboxSchema = `
CREATE TABLE IF NOT EXISTS lifeos_notice (
 id bigserial PRIMARY KEY, member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 app text NOT NULL, event text NOT NULL, subject text NOT NULL,
 created timestamptz NOT NULL DEFAULT now(), seen boolean NOT NULL DEFAULT false, dismissed boolean NOT NULL DEFAULT false,
 UNIQUE(member, app, event, subject)
);
ALTER TABLE lifeos_notice ADD COLUMN IF NOT EXISTS snoozed_until timestamptz;
ALTER TABLE lifeos_device ADD COLUMN IF NOT EXISTS active_at timestamptz;
CREATE TABLE IF NOT EXISTS lifeos_notice_link(
 notice bigint NOT NULL REFERENCES lifeos_notice(id) ON DELETE CASCADE, item text NOT NULL, PRIMARY KEY(notice,item)
);
CREATE INDEX IF NOT EXISTS notice_target ON lifeos_notice_link(item);
CREATE INDEX IF NOT EXISTS notice_feed ON lifeos_notice(member,id DESC);
CREATE OR REPLACE FUNCTION lifeos_import_notice() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT NEW.concealed AND NEW.state IN ('complete','partial','failed') AND OLD.state<>NEW.state THEN
   INSERT INTO lifeos_notice(member,app,event,subject) VALUES(NEW.owner,NEW.app,NEW.state,NEW.id) ON CONFLICT DO NOTHING;
 END IF;
 RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER import_notice AFTER UPDATE OF state ON media_imports FOR EACH ROW EXECUTE FUNCTION lifeos_import_notice();
`

func Notice(a platform.AppRequest, event, key string) error {
	_, e := a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_notice(member,app,event,subject) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", a.ID, a.App, event, platform.Digest(key))
	return e
}

type WallItem struct {
	Silent  bool      `json:"silent,omitempty"`
	Group   string    `json:"group,omitempty"`
	Detail  string    `json:"detail,omitempty"`
	ID      int64     `json:"id"`
	App     string    `json:"app"`
	Event   string    `json:"event"`
	Created time.Time `json:"created"`
	Seen    bool      `json:"seen"`
	Count   int       `json:"count,omitempty"`
	Target  string    `json:"target,omitempty"`
}

func Inbox(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Action  string `json:"action"`
		ID      int64  `json:"id"`
		Compact bool   `json:"compact"`
		Smart   bool   `json:"smart"`
		Active  bool   `json:"active"`
		Until   int64  `json:"until"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	who, err := platform.SessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	channel := platform.ClientChannel(r)
	if _, err = tx.ExecContext(ctx, "UPDATE lifeos_device SET last_seen=now(),client=$2 WHERE session_key=$1 AND (last_seen IS NULL OR last_seen<now()-interval '5 minutes' OR client<>$2)", platform.SessionDigest(r), channel); err != nil {
		return nil, err
	}
	rules := map[string]profilemodel.NotificationRule{}
	preferences, e := tx.QueryContext(ctx, "SELECT app,event,channels FROM lifeos_delivery WHERE member=$1", who.ID)
	if e != nil {
		return nil, e
	}
	for preferences.Next() {
		var app, event string
		var raw []byte
		if e = preferences.Scan(&app, &event, &raw); e != nil {
			preferences.Close()
			return nil, e
		}
		var v profilemodel.NotificationRule
		if json.Unmarshal(raw, &v) == nil {
			rules[app+"/"+event] = v
		}
	}
	preferences.Close()
	if preferences.Err() != nil {
		return nil, preferences.Err()
	}
	var delivery noticeContext
	if in.Smart {
		if in.Active {
			if _, err = tx.ExecContext(ctx, "UPDATE lifeos_device SET active_at=now() WHERE session_key=$1 AND (active_at IS NULL OR active_at<now()-interval '8 seconds')", platform.SessionDigest(r)); err != nil {
				return nil, err
			}
		}
		delivery, err = loadNoticeContext(s, platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: who, Session: platform.SessionDigest(r)}}, time.Now())
		if err != nil {
			return nil, err
		}
	}
	switch in.Action {
	case "snooze":
		until := time.UnixMilli(in.Until)
		if in.ID <= 0 || !until.After(time.Now()) || until.After(time.Now().Add(31*24*time.Hour)) {
			return nil, platform.Bad("Choose a future time within 31 days")
		}
		_, err = tx.ExecContext(ctx, `UPDATE lifeos_notice n SET snoozed_until=$3,seen=false WHERE n.member=$1 AND NOT n.dismissed AND (n.id=$2 OR
   ($4 AND EXISTS(SELECT FROM lifeos_notice ref WHERE ref.member=n.member AND ref.id=$2 AND n.app=ref.app AND n.event=ref.event AND n.created<=ref.created AND n.id<=$2 AND (n.snoozed_until IS NULL OR n.snoozed_until<=now()) AND n.event NOT IN ('room-invite','radio-recording') AND NOT(n.app='cinema' AND n.event='complete'))))`, who.ID, in.ID, until, in.Compact)
		if err != nil {
			return nil, err
		}
	case "", "list", "open":
	case "read", "dismiss", "readAll":
		if in.ID < 1 {
			return nil, platform.Bad("Choose a notification")
		}
		_, err = tx.ExecContext(ctx, `UPDATE lifeos_notice n SET seen=true,dismissed=n.dismissed OR $3='dismiss' WHERE n.member=$1 AND NOT n.dismissed AND (n.id=$2 OR ($3='readAll' AND n.id<=$2) OR
($4 AND $3='dismiss' AND EXISTS(SELECT FROM lifeos_notice ref WHERE ref.member=n.member AND ref.id=$2 AND n.app=ref.app AND n.event=ref.event AND n.created<=ref.created AND n.id<=$2 AND (n.snoozed_until IS NULL OR n.snoozed_until<=now()) AND NOT (n.event IN ('room-invite','radio-recording') OR n.app='cinema' AND n.event='complete'))))`, who.ID, in.ID, in.Action, in.Compact)
		if err != nil {
			return nil, err
		}
	default:
		return nil, platform.Bad("Unknown notification action")
	}
	rows, err := tx.QueryContext(ctx, `SELECT n.id,n.app,n.event,n.created,n.seen,CASE
WHEN NOT $2 OR EXISTS (SELECT FROM lifeos_app_lock k WHERE k.member=n.member AND k.app=n.app) THEN ''
WHEN n.event='room-invite' AND n.app IN ('music','cinema') THEN n.subject
WHEN n.app='cinema' AND n.event='complete' AND NOT coalesce(l.restricted,false) THEN coalesce((SELECT cc.id FROM cinema_collections cc WHERE cc.id=n.subject AND cc.owner=n.member),'')
WHEN n.app='music' AND n.event='radio-recording' THEN coalesce((SELECT j.result FROM radio_job j WHERE j.id=n.subject AND j.owner=n.member AND j.state='completed'),'')
ELSE '' END FROM lifeos_notice n
 JOIN members m ON m.id=n.member
 LEFT JOIN lifeos_access l ON l.member=m.id
 LEFT JOIN lifeos_app_policy p ON p.member=m.id AND p.app=n.app
 LEFT JOIN cinema_access c ON c.member=m.id
 WHERE n.member=$1 AND NOT n.dismissed AND (n.snoozed_until IS NULL OR n.snoozed_until<=now()) AND NOT (n.app IN ('health','daily') AND n.event='activity') AND n.created>now()-interval '90 days'
 AND (m.role='owner' OR CASE WHEN n.app='cinema' THEN coalesce(c.enabled,true)
 ELSE coalesce(p.enabled,NOT coalesce(l.restricted,false)) END)
ORDER BY greatest(n.created,n.snoozed_until) DESC,n.id DESC LIMIT 150`, who.ID, in.Compact)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []WallItem{}
	var unseen []int64
	groups := map[[3]string]int{}
	for rows.Next() {
		var x WallItem
		if err = rows.Scan(&x.ID, &x.App, &x.Event, &x.Created, &x.Seen, &x.Target); err != nil {
			return nil, err
		}
		if r.Header.Get("X-LifeOS-Daily") == "1" && (x.App == "health" || x.App == "mind") {
			x.App = "daily"
		}
		family := profilemodel.AppFamily(x.App)
		rule, exists := rules[family+"/"+x.Event]
		if !exists {
			rule, exists = rules[family+"/"]
		}
		if exists && (channel == "Web" && !rule.Web || channel == "Android" && !rule.Android || channel == "Windows" && !rule.Windows) {
			continue
		}
		if in.Smart {
			x.Silent = noticeSilent(delivery, channel, x.Event, rule, exists)
		}
		if exists && rule.Priority == "quiet" {
			x.Seen = true
		}
		if in.Action == "open" && !x.Seen {
			unseen = append(unseen, x.ID)
			x.Seen = true
		}
		if x.Event == "room-invite" {
			if x.Target == "" {
				continue
			}
			x.Target = mediamodel.RoomInvitation(x.App, x.Target)
			if x.Target == "" {
				continue
			}
		}
		if in.Compact && (!exists || rule.Group) && x.Target == "" && x.Event != "radio-recording" && !(x.App == "cinema" && x.Event == "complete") {
			key := [3]string{x.App, x.Event, x.Target}
			if index, ok := groups[key]; ok {
				items[index].Count++
				items[index].Seen = items[index].Seen && x.Seen
				continue
			}
			groups[key] = len(items)
			x.Count = 1
		}
		items = append(items, x)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	filtered := items[:0]
	for _, x := range items {
		if x.Event == "room-invite" {
			_, id, ok := strings.Cut(x.Target, "|")
			if !ok {
				continue
			}
			if x.App == "music" {
				a, e := s.AppSession(ctx, tx, r, "music")
				if e != nil || a.Check() != nil || a.Protected {
					continue
				}
				track, e := (platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: a}).Get(id, false)
				if e != nil || track.Audience != "household" {
					continue
				}
			} else if x.App == "cinema" {
				a, e := cinemamodel.CinemaMember(ctx, tx, r)
				if e != nil || a.Hidden() || a.Protected || a.Authorize(ctx, tx, "") != nil {
					continue
				}
				movie, e := cinemamodel.CinemaOne(ctx, tx, a, id, false)
				if e != nil || !movie.Shared {
					continue
				}
			} else {
				continue
			}
		}
		filtered = append(filtered, x)
	}
	items = filtered
	rank := func(x WallItem) int {
		f := profilemodel.AppFamily(x.App)
		v, ok := rules[f+"/"+x.Event]
		if !ok {
			v = rules[f+"/"]
		}
		if v.Priority == "high" {
			return 0
		}
		if v.Priority == "quiet" {
			return 2
		}
		return 1
	}
	slices.SortStableFunc(items, func(a, b WallItem) int { return rank(a) - rank(b) })
	// Only acknowledge rows actually returned by this authorised snapshot.
	if len(unseen) > 0 {
		if _, err = tx.ExecContext(ctx, "UPDATE lifeos_notice SET seen=true WHERE member=$1 AND id=ANY($2) AND created<=now() AND NOT seen", who.ID, unseen); err != nil {
			return nil, err
		}
	}
	result := platform.Fields{"items": items}
	if in.Smart {
		if !delivery.BusyUntil.IsZero() {
			result["busyUntil"] = delivery.BusyUntil.UnixMilli()
		}
		digest := map[string]int{}
		for index, x := range items {
			if time.Since(x.Created) > 24*time.Hour {
				continue
			}
			key := "updates"
			switch x.Event {
			case "failed", "partial", "job-failed", "job-partial", "shield-outage", "shield-stale", "shield-threats":
				key = "attention"
			case "morse-message", "room-invite", "project-activity", "games-turn":
				key = "household"
			case "study-reminder", "daily-reminder", "daily-summary", "weekly-summary", "practice-due", "interval":
				key = "routine"
			case "complete", "job-complete", "ready", "radio-recording":
				key = "ready"
			}
			items[index].Group = key
			digest[key] += max(x.Count, 1)
		}
		result["digest"] = digest
	}
	return result, tx.Commit()
}

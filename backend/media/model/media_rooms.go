package model

import (
	"context"
	"database/sql"
	"lifeos/backend/internal/platform"
	"net/http"
	"slices"
	"sync"
	"time"
)

type RoomCommand struct {
	Ready    bool    `json:"ready"`
	Speed    float64 `json:"speed"`
	Revision int64   `json:"revision"`
	Action   string  `json:"action"`
	Code     string  `json:"code"`
	Item     string  `json:"item"`
	Playing  bool    `json:"playing"`
	Position float64 `json:"position"`
	Reaction string  `json:"reaction"`
}

type roomGuest struct {
	name  string
	ready bool
	seen  time.Time
}

type roomState struct {
	host        string
	shared      bool
	revision    int64
	ping        time.Time
	media       string
	position    float64
	playing     bool
	speed       float64
	changed     time.Time
	members     map[string]roomGuest
	reactions   []string
	suggestions map[string]map[string]bool
}

var roomHub = struct {
	sync.Mutex
	rooms map[string]*roomState
}{rooms: map[string]*roomState{}}

// The server transports only playback commands. Every media request (including
// a change of episode) still needs the caller's own grant, selection and ticket.
func MediaRoom(app, memberID, name, session string, q RoomCommand, canPlay func(string) bool) (any, error) {
	if session == "" || len(q.Item) > 128 || len(q.Code) > 32 || q.Position < 0 || q.Position > 864000 {
		return nil, platform.Bad("Invalid playback state")
	}
	if q.Speed == 0 {
		q.Speed = 1
	}
	if q.Speed < .25 || q.Speed > 4 {
		return nil, platform.Bad("Check playback speed")
	}
	now := time.Now()
	guest := platform.Digest(memberID + "/" + session)
	if q.Action == "start" || q.Action == "publish" || q.Action == "vote" {
		if q.Item == "" || !canPlay(q.Item) {
			return nil, platform.Bad("Choose shared media available to the household")
		}
	}
	roomHub.Lock()
	for key, v := range roomHub.rooms {
		if now.Sub(v.ping) > 90*time.Second {
			delete(roomHub.rooms, key)
		}
	}
	if q.Action == "start" {
		q.Code = ""
		if len(roomHub.rooms) >= 128 {
			roomHub.Unlock()
			return nil, platform.Bad("Try again after a room closes")
		}
		for key, v := range roomHub.rooms {
			if v.host == guest && len(key) > len(app) && key[:len(app)+1] == app+"/" {
				if v.media == q.Item {
					// Repeated Host after a lost HTTP reply returns the same room.
					q.Code = key[len(app)+1:]
					break
				}
				delete(roomHub.rooms, key)
			}
		}
		if q.Code == "" {
			q.Code = platform.RandomID()[:10]
			roomHub.rooms[app+"/"+q.Code] = &roomState{ping: now, host: guest, speed: q.Speed, media: q.Item, position: q.Position, playing: q.Playing, changed: now, members: map[string]roomGuest{}, suggestions: map[string]map[string]bool{}}
		}
	}
	key := app + "/" + q.Code
	room := roomHub.rooms[key]
	if room == nil {
		roomHub.Unlock()
		return nil, platform.Missing
	}
	item := room.media
	roomHub.Unlock()
	if q.Action != "leave" && !canPlay(item) {
		return nil, platform.Forbidden
	}
	roomHub.Lock()
	defer roomHub.Unlock()
	if room != roomHub.rooms[key] || room.media != item {
		return nil, platform.Problem{Code: 409, Text: "Room changed. Reconnecting."}
	}
	for k, g := range room.members {
		if now.Sub(g.seen) > 60*time.Second {
			delete(room.members, k)
		}
	}
	_, joined := room.members[guest]
	host := room.host == guest
	if !joined && !host && q.Action != "join" {
		return nil, platform.Forbidden
	}
	if host {
		room.ping = now
	}
	switch q.Action {
	case "invite":
		if !host {
			return nil, platform.Forbidden
		}
	case "controls":
		if !host {
			return nil, platform.Forbidden
		}
		room.shared = !room.shared
	case "pause", "resume", "seek":
		if !host && !room.shared {
			return nil, platform.Forbidden
		}
		if q.Revision == room.revision {
			if q.Action == "seek" {
				room.position = q.Position
			} else {
				if room.playing {
					room.position += now.Sub(room.changed).Seconds() * room.speed
				}
				room.playing = q.Action == "resume"
			}
			room.changed = now
			room.revision++
		}
	case "leave":
		delete(room.members, guest)
		if host {
			delete(roomHub.rooms, key)
		}
		return platform.Done, nil
	case "publish":
		if !host {
			return nil, platform.Forbidden
		}
		if q.Revision != room.revision {
			break
		}
		if room.media != q.Item || room.playing != q.Playing || room.speed != q.Speed {
			room.revision++
			if room.media != q.Item {
				for k, g := range room.members {
					g.ready = false
					room.members[k] = g
				}
			}
		}
		room.speed = q.Speed
		room.media = q.Item
		room.playing = q.Playing
		room.position = q.Position
		room.changed = now
		delete(room.suggestions, q.Item)
	case "react":
		if !slices.Contains([]string{"♥", "👏", "✨", "😂"}, q.Reaction) {
			return nil, platform.Bad("Choose an available reaction")
		}
		room.reactions = append([]string{name + " " + q.Reaction}, room.reactions...)
		room.reactions = room.reactions[:min(4, len(room.reactions))]
	case "vote":
		if app != "music" || q.Item == item {
			return nil, platform.Bad("Choose another shared song")
		}
		if room.suggestions[q.Item] == nil {
			if len(room.suggestions) >= 40 {
				return nil, platform.Bad("The suggestion queue is full")
			}
			room.suggestions[q.Item] = map[string]bool{}
		}
		room.suggestions[q.Item][memberID] = true
	case "start", "join", "poll":
	default:
		return nil, platform.Bad("Unknown room action")
	}
	room.members[guest] = roomGuest{name, q.Ready && (q.Item == "" || q.Item == room.media), now}
	people := []string{}
	ready := []string{}
	for _, p := range room.members {
		people = append(people, p.name)
		if p.ready {
			ready = append(ready, p.name)
		}
	}
	slices.Sort(people)
	pos := room.position
	if room.playing {
		pos += time.Since(room.changed).Seconds() * room.speed
	}
	votes := map[string]int{}
	for id, m := range room.suggestions {
		votes[id] = len(m)
	}
	return platform.Fields{"code": q.Code, "revision": room.revision, "shared": room.shared, "apply": host && q.Revision != room.revision, "host": host, "item": room.media, "people": people, "playing": room.playing, "position": pos, "ready": ready, "speed": room.speed, "reactions": append([]string{}, room.reactions...), "votes": votes}, nil
}

func MusicRoom(a platform.AppRequest, r *http.Request) (any, error) {
	var in RoomCommand
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	if in.Action == "resolve" {
		rs, err := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.id=$3 AND i.kind='track' AND i.audience='household'", a.App, a.ID, in.Item)
		if err != nil {
			return nil, err
		}
		result, _, err := a.ScanPage(rs, 1)
		if err != nil {
			return nil, err
		}
		if len(result) != 1 {
			return nil, platform.Missing
		}
		return platform.Fields{"media": result[0]}, nil
	}
	out, err := MediaRoom("music", a.ID, a.Name, a.Session, in, func(id string) bool {
		x, e := a.Get(id, false)
		return e == nil && x.Kind == "track" && x.Audience == "household"
	})
	if err == nil && in.Action == "invite" {
		err = InviteHousehold(a.Ctx, a.Tx, "music", a.ID, in.Code)
	}
	return out, err
}

func InviteHousehold(ctx context.Context, tx *sql.Tx, app, id, code string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO lifeos_notice(member,app,event,subject)
 SELECT m.id,$1,'room-invite',$3 FROM members m
 LEFT JOIN lifeos_access l ON l.member=m.id
 LEFT JOIN lifeos_app_policy p ON p.member=m.id AND p.app=$1
 LEFT JOIN cinema_access c ON c.member=m.id
 WHERE m.active AND m.id<>$2 AND (m.role='owner' OR CASE WHEN $1='cinema' THEN coalesce(c.enabled,true)
 ELSE coalesce(p.enabled,NOT coalesce(l.restricted,false)) END)
 AND NOT EXISTS (SELECT FROM lifeos_notice n WHERE n.member=m.id AND n.app=$1 AND n.event='room-invite' AND n.created>now()-interval '1 minute')
 ON CONFLICT DO NOTHING`, app, id, code)
	return err
}

// The notice carries only a short-lived locator. The media clients still
// resolve the item against the member's own library, with normal age gates.
func RoomInvitation(app, code string) string {
	roomHub.Lock()
	defer roomHub.Unlock()
	if room := roomHub.rooms[app+"/"+code]; room != nil && time.Since(room.ping) < 90*time.Second {
		return code + "|" + room.media
	}
	return ""
}

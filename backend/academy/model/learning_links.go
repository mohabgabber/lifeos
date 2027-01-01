package model

import (
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/platform"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// A locator is deliberately opaque here. Academy cannot fetch or import
// anything from another app. The reader resolves it after its own PIN gate.
// No source title, quote, URL, access token or media bytes are copied.
type StudyLocator struct {
	App      string  `json:"app"`
	ID       string  `json:"id"`
	Document string  `json:"document,omitempty"`
	Anchor   string  `json:"anchor,omitempty"`
	Page     int     `json:"page,omitempty"`
	Offset   float64 `json:"offset,omitempty"`
	Time     float64 `json:"time,omitempty"`
}

func (s StudyLocator) Valid() bool {
	if s.ID == "" || len(s.ID) > 220 || strings.ContainsAny(s.ID, "/\\\r\n\x00") || s.Page < 0 || s.Page > 1000000 || s.Offset < 0 || s.Offset > 1 || s.Time < 0 || s.Time > 1e9 {
		return false
	}
	switch s.App {
	case "research":
		return s.Document != "" && len(s.Document) <= 256 && len(s.Anchor) <= 512 && s.Page == 0 && s.Offset == 0 && s.Time == 0
	case "web":
		u, e := url.Parse(s.Document)
		return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && len(s.Document) <= 4096 && s.Anchor == "" && s.Page == 0 && s.Offset == 0 && s.Time == 0
	}
	return false
}

type StudyLink struct {
	Source   StudyLocator `json:"source"`
	Course   string       `json:"course"`
	Question string       `json:"question"`
	Answer   string       `json:"answer"`
	Stage    int          `json:"stage"`
	Due      int64        `json:"due"`
}

func StudyLinks(a platform.AppRequest, r *http.Request) (any, error) {
	var in struct {
		Command string    `json:"command"`
		ID      string    `json:"id"`
		Version int       `json:"version"`
		Cursor  string    `json:"cursor"`
		Key     string    `json:"key"`
		Card    StudyLink `json:"card"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	const kind = "study-link"
	if in.Command == "list" {
		list, next, e := a.Items([]string{kind}, in.Cursor)
		if e != nil {
			return nil, e
		}
		for _, v := range list {
			if !v.Owned || v.Audience != "private" {
				return nil, platform.Forbidden
			}
		}
		return platform.Fields{"items": list, "next": next}, nil
	}
	now := time.Now()
	var item platform.AppItem
	var card StudyLink
	if in.Command == "create" {
		if len(in.Key) < 16 || len(in.Key) > 100 || !in.Card.Source.Valid() {
			return nil, platform.Bad("Choose an open source")
		}
		// A retried save must not create a second card or reset a review.
		key, err := platform.AppProof("learning", a.ID, "study-create", in.Key)
		if err != nil {
			return nil, err
		}
		id := platform.Digest(key)
		if _, err = a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,127))", id); err != nil {
			return nil, err
		}
		old, err := a.Get(id, true)
		if err == nil {
			if old.Kind != kind || !old.Owned || old.Audience != "private" {
				return nil, platform.Missing
			}
			return old, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		item = platform.AppItem{Kind: kind, Audience: "private", ID: id}
		card = StudyLink{Source: in.Card.Source, Due: now.UnixMilli()}
	} else {
		var e error
		item, e = a.Get(in.ID, true)
		if errors.Is(e, sql.ErrNoRows) {
			return nil, platform.Missing
		}
		if e != nil {
			return nil, e
		}
		if item.Kind != kind || !item.Owned || item.Audience != "private" {
			return nil, platform.Missing
		}
		if in.Version != item.Version {
			return nil, platform.Problem{Code: 409, Text: "Card changed on another device. Refresh first."}
		}
		if e = json.Unmarshal(item.Data, &card); e != nil {
			return nil, e
		}
	}
	switch in.Command {
	case "delete":
		return platform.Done, a.Erase(item.ID, item.Version)
	case "create", "edit":
		card.Question = strings.TrimSpace(in.Card.Question)
		answer := strings.TrimSpace(in.Card.Answer)
		if in.Command == "edit" && answer != card.Answer {
			card.Due = now.UnixMilli()
			card.Stage = 0
		}
		card.Answer = answer
		if in.Card.Due > 0 {
			if in.Card.Due > now.AddDate(10, 0, 0).UnixMilli() {
				return nil, platform.Bad("Choose a revision date within ten years")
			}
			card.Due = max(in.Card.Due, now.UnixMilli())
		}
		if card.Question == "" || utf8.RuneCountInString(card.Question) > 300 || utf8.RuneCountInString(card.Answer) > 3000 {
			return nil, platform.Bad("Enter a question up to 300 characters and an answer up to 3,000")
		}
		if in.Card.Course != "" && card.Course != in.Card.Course {
			course, e := a.Get(in.Card.Course, false)
			if e != nil || !course.Owned || course.Kind != "course" {
				return nil, platform.Bad("Choose one of your courses")
			}
		}
		card.Course = in.Card.Course
	case "again", "known":
		if card.Due > now.UnixMilli() {
			return nil, platform.Bad("This card is scheduled for later")
		}
		if card.Answer == "" {
			return nil, platform.Bad("Add your answer before reviewing")
		}
		if in.Command == "again" {
			card.Stage = 0
			card.Due = now.Add(10 * time.Minute).UnixMilli()
		} else {
			intervals := []int{1, 3, 7, 14, 30, 60}
			card.Due = now.UTC().AddDate(0, 0, intervals[min(len(intervals)-1, card.Stage)]).UnixMilli()
			card.Stage = min(len(intervals), card.Stage+1)
		}
	default:
		return nil, platform.Bad("Choose a study action")
	}
	return a.Save(item, card)
}

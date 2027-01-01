package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

// A day is a view over independent private entries. Appending from two devices
// never rewrites a shared document. Edits require the original entry revision.
type diaryRef struct {
	App    string `json:"app"`
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

type diaryMedia struct {
	ID   string `json:"id"`
	Mime string `json:"mime"`
	Size int    `json:"size"`
}

type diaryBody struct {
	Title    string         `json:"title,omitempty"`
	Document *diaryDocument `json:"document,omitempty"`

	Day        string     `json:"day"`
	At         int64      `json:"at"`
	Text       string     `json:"text"`
	Transcript string     `json:"transcript"`
	Refs       []diaryRef `json:"refs"`
}

type diaryEntry struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	diaryBody
	Media []diaryMedia `json:"media"`
}

type diaryInput struct {
	Appearance *diaryAppearance `json:"appearance,omitempty"`
	Draft      string           `json:"draft,omitempty"`

	ID      string `json:"id"`
	Version int    `json:"version"`
	Cursor  string `json:"cursor"`
	Retry   bool   `json:"retry"`
	diaryBody
	Media []string `json:"media"`
}

// A request may have committed just before the client lost its connection.
// Acknowledge only the identical preceding write, including ordered media.
// Every other stale version must follow normal conflict resolution.
func (in diaryInput) replay(x appItem) (diaryEntry, bool) {
	var prior diaryEntry
	if in.Draft == "" || !diaryID.MatchString(in.Draft) || !x.Owned || x.Kind != "entry" || x.Audience != "private" || x.Version != in.Version+1 ||
		json.Unmarshal(x.Data, &prior) != nil || prior.Version != x.Version || prior.ID != x.ID || len(prior.Media) != len(in.Media) {
		return diaryEntry{}, false
	}
	for i, id := range in.Media {
		if prior.Media[i].ID != id {
			return diaryEntry{}, false
		}
	}
	if in.Refs == nil {
		in.Refs = []diaryRef{}
	}
	sent, err := json.Marshal(in.diaryBody)
	if err != nil {
		return diaryEntry{}, false
	}
	saved, err := json.Marshal(prior.diaryBody)
	return prior, err == nil && bytes.Equal(saved, sent)
}

func (s *server) diaryAPI(a appRequest, op string, r *http.Request) (any, error) {
	if op == "upload" {
		return diaryUpload(a, r)
	}
	var in diaryInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	switch op {
	case "list":
		page, err := diaryList(a, in.Cursor)
		if err != nil || in.Cursor != "" {
			return page, err
		}
		prefs, err := a.personalSnapshot("appearance", "editor")
		if err != nil {
			return nil, err
		}
		if prefs.Version > 0 {
			page["appearance"] = prefs.Data
		}
		return page, nil
	case "appearance":
		if !in.Appearance.valid() {
			return nil, bad("Check the writing preferences")
		}
		prefs, err := a.personal("appearance", "editor")
		if err != nil {
			return nil, err
		}
		_, err = a.save(prefs, in.Appearance)
		return done, err
	case "media":
		data, mime, err := diaryRead(a, in.ID)
		if err != nil {
			return nil, err
		}
		return fields{"bytes": data, "mime": mime}, nil
	case "transcribe":
		return diaryTranscribe(a, in.ID, in.Retry)
	case "discard":
		x, err := diaryItem(a, in.ID, "media", true)
		if err != nil {
			return nil, err
		}
		if x.Parent != "" {
			return nil, bad("Remove this attachment by editing its entry")
		}
		return done, a.erase(x.ID, x.Version)
	}
	if err := privacyLock(a); err != nil {
		return nil, err
	}
	x := appItem{Kind: "entry", Audience: "private"}
	if in.ID != "" {
		var err error
		x, err = diaryItem(a, in.ID, "entry", true)
		if err != nil {
			return nil, err
		}
		if in.Version != x.Version {
			if op == "save" {
				if prior, ok := in.replay(x); ok {
					return prior, nil
				}
			}
			return nil, problem{409, "This entry changed. Reopen it before editing."}
		}
	} else if in.Version != 0 || op != "save" {
		return nil, bad("Choose an entry")
	}
	if op == "erase" {
		if _, err := a.tx.ExecContext(a.ctx, `DELETE FROM lifeos_item WHERE app='diary' AND owner=$1 AND kind='media' AND parent=$2`, a.ID, x.ID); err != nil {
			return nil, err
		}
		return done, a.erase(x.ID, x.Version)
	}
	if len(in.Text) > 100000 || len(in.Transcript) > 100000 || len(in.Refs) > 24 || len(in.Media) > 12 {
		return nil, bad("Use up to 12 attachments, 24 references and 100 KB each of writing and transcript")
	}
	if err := in.validateDocument(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Title) == "" && len(in.Refs) == 0 && len(in.Media) == 0 && strings.TrimSpace(in.Text) == "" && strings.TrimSpace(in.Transcript) == "" {
		return nil, bad("Write something or add an attachment")
	}
	if in.Refs == nil {
		in.Refs = []diaryRef{}
	}
	var old diaryEntry
	if x.Version > 0 {
		if err := json.Unmarshal(x.Data, &old); err != nil {
			return nil, err
		}
		in.Day, in.At = old.Day, old.At
		if old.Document != nil && in.Document == nil {
			return nil, problem{409, "Update LifeOS to edit this formatted entry."}
		}
	} else {
		day, err := time.Parse(time.DateOnly, in.Day)
		delta := time.UnixMilli(in.At).Sub(day)
		if err != nil || in.At < 1 || in.At > time.Now().Add(24*time.Hour).UnixMilli() || delta < -14*time.Hour || delta >= 36*time.Hour {
			return nil, bad("Check the entry date and local time")
		}
		x.ID = randomID()
		if in.Draft != "" {
			if !diaryID.MatchString(in.Draft) {
				return nil, bad("Invalid draft identifier")
			}
			// Retries after a lost response cannot create a second entry.
			x.ID = digest("diary/entry/" + a.ID + "/" + in.Draft)
			if removed, err := privacyErased(a, x.ID); err != nil {
				return nil, err
			} else if removed {
				return nil, problem{409, "This entry was deleted from Privacy Center. The old draft cannot sync."}
			}
			prior, err := a.get(x.ID, true)
			if err == nil {
				if existing, ok := in.replay(prior); ok {
					return existing, nil
				}
				return nil, problem{409, "This draft has already synced with different content."}
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
		}
		// This sort key is immutable. It contains no text or reference data.
		x.Parent = fmt.Sprintf("%s/%013d/%s", in.Day, in.At, x.ID)
	}
	// References are deliberately selected snapshots. Neither the reader nor
	// the transcription worker dereferences IDs into private source apps.
	verified := map[string]bool{}
	for _, ref := range in.Refs {
		if !slices.Contains([]string{"music", "cinema", "health", "daily", "location"}, ref.App) || len(ref.ID) > 320 || len(ref.Title) > 512 || strings.TrimSpace(ref.Title) == "" || len(ref.Detail) > 2000 {
			return nil, bad("Check the linked item")
		}
		if ref.App == "location" {
			continue
		} // An explicitly selected name without coordinates.
		if !verified[ref.App] && !slices.Contains(old.Refs, ref) {
			if ref.App == "cinema" {
				actor, err := cinemaMember(a.ctx, a.tx, r)
				if err != nil {
					return nil, err
				}
				if err = actor.authorize(a.ctx, a.tx, ""); err != nil {
					return nil, err
				}
				verified[ref.App] = true
				continue
			}
			access, err := s.appPolicy(a.ctx, a.tx, appSession{member: a.member, Session: a.Session, App: ref.App})
			if err != nil {
				return nil, err
			}
			if err = access.check(); err != nil {
				return nil, err
			}
			verified[ref.App] = true
		}
	}

	// Lock in a stable order if two devices try to attach the same drafts.
	media := map[string]diaryMedia{}
	ids := slices.Clone(in.Media)
	slices.Sort(ids)
	for _, id := range ids {
		if id == "" || media[id].ID != "" {
			return nil, bad("Select each attachment once")
		}
		item, err := diaryItem(a, id, "media", true)
		if err != nil {
			return nil, err
		}
		if item.Parent != "" && item.Parent != x.ID {
			return nil, problem{409, "This attachment already belongs to an entry"}
		}
		var file diaryMedia
		if err = json.Unmarshal(item.Data, &file); err != nil {
			return nil, err
		}
		if item.Parent == "" {
			if _, err = a.tx.ExecContext(a.ctx, "UPDATE lifeos_item SET parent=$3 WHERE app='diary' AND owner=$1 AND id=$2 AND kind='media'", a.ID, id, x.ID); err != nil {
				return nil, err
			}
		}
		media[id] = file
	}
	if in.Document != nil {
		for _, block := range in.Document.Blocks {
			for _, id := range block.Media {
				voice := strings.HasPrefix(media[id].Mime, "audio/")
				if voice != (block.Type == "voice") || voice && id == in.Document.Cover {
					return nil, bad("Check the attachment type")
				}
			}
		}
	}
	e := diaryEntry{ID: x.ID, Version: x.Version + 1, diaryBody: in.diaryBody, Media: []diaryMedia{}}
	for _, id := range in.Media {
		e.Media = append(e.Media, media[id])
	}
	if x.Version > 0 {
		if _, err := a.tx.ExecContext(a.ctx, `DELETE FROM lifeos_item WHERE app='diary' AND owner=$1 AND parent=$2 AND kind='media' AND NOT(id=ANY(coalesce($3::text[],'{}')))`, a.ID, x.ID, ids); err != nil {
			return nil, err
		}
		if old.Title != in.Title || old.Text != in.Text || old.Transcript != in.Transcript {
			if _, err := a.tx.ExecContext(a.ctx, `DELETE FROM lifeos_listen WHERE app='diary' AND member=$1 AND item=$2`, a.ID, x.ID); err != nil {
				return nil, err
			}
			if _, err := a.tx.ExecContext(a.ctx, `DELETE FROM lifeos_listen_position WHERE app='diary' AND member=$1 AND item=$2`, a.ID, x.ID); err != nil {
				return nil, err
			}
		}
	}
	if _, err := a.save(x, e); err != nil {
		return nil, err
	}
	// Queue as part of the save, so navigating away cannot lose the request.
	if os.Getenv("DIARY_STT_URL") != "" {
		for _, file := range e.Media {
			if file.Mime == "audio/wav" {
				if _, err := a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_diary_transcription(owner,media,status) VALUES($1,$2,'queued') ON CONFLICT DO NOTHING", a.ID, file.ID); err != nil {
					return nil, err
				}
			}
		}
	}
	return e, nil
}

func diaryItem(a appRequest, id, kind string, lock bool) (appItem, error) {
	x, err := a.get(id, lock)
	if err != nil {
		return x, err
	}
	if !x.Owned || x.Kind != kind || x.Audience != "private" {
		return x, missing
	}
	return x, nil
}

func diaryList(a appRequest, cursor string) (fields, error) {
	if len(cursor) > 128 {
		return nil, bad("Check the journal position")
	}
	const page = 30
	rows, err := a.tx.QueryContext(a.ctx, appItemQuery+` AND i.owner=$2 AND i.audience='private' AND i.kind='entry' AND ($3='' OR i.parent<$3) ORDER BY i.parent DESC LIMIT $4`, a.App, a.ID, cursor, page+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []diaryEntry{}
	var audio []string
	last, next := "", ""
	for rows.Next() {
		if len(items) == page {
			next = last
			break
		}
		x, err := a.readItem(rows)
		if err != nil {
			return nil, err
		}
		var e diaryEntry
		if err = json.Unmarshal(x.Data, &e); err != nil {
			return nil, err
		}
		if e.Transcript == "" {
			for _, file := range e.Media {
				if file.Mime == "audio/wav" {
					audio = append(audio, file.ID)
				}
			}
		}
		items = append(items, e)
		last = x.Parent
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(audio) > 0 {
		if err = diaryTranscripts(a, items, audio); err != nil {
			return nil, err
		}
	}
	return fields{"items": items, "nextCursor": next}, nil
}

// A transcript is a derived view until the author edits it. A background job
// never changes an entry revision, and a manual transcript takes precedence.
func diaryTranscripts(a appRequest, items []diaryEntry, audio []string) error {
	rows, err := a.tx.QueryContext(a.ctx, "SELECT media,sealed FROM lifeos_diary_transcription WHERE owner=$1 AND media=ANY($2) AND status='ready'", a.ID, audio)
	if err != nil {
		return err
	}
	defer rows.Close()
	ready := map[string]string{}
	for rows.Next() {
		var id string
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return err
		}
		raw, err := appSeal(a.App, a.ID, "transcript/"+id, data, false)
		if err != nil {
			return err
		}
		ready[id] = string(raw)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for i, e := range items {
		if e.Transcript != "" {
			continue
		}
		var text []string
		for _, file := range e.Media {
			if file.Mime != "audio/wav" {
				continue
			}
			if ready[file.ID] == "" {
				text = nil
				break
			}
			text = append(text, ready[file.ID])
		}
		joined := strings.Join(text, "\n\n")
		if len(joined) <= 100000 {
			items[i].Transcript = joined
		}
	}
	return nil
}

package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// Each chunk names its owning application. The service has no file or URL
// loader. It accepts only a short passage already visible to this user.
type listenInput struct {
	App        string `json:"app"`
	Source     string `json:"source"`
	Text       string `json:"text"`
	Voice      string `json:"voice"`
	Background bool   `json:"background"`
}

func (in listenInput) valid() bool {
	switch in.App {
	case "diary":
		if in.Source == "" {
			return false
		}
	case "home", "hobbies", "learning", "careers":
	default:
		return false
	}
	return len(in.Source) <= 128 && (in.Voice == "ljspeech" || in.Voice == "af_heart" || in.Voice == "bm_george") &&
		utf8.RuneCountInString(in.Text) <= 320 && strings.TrimSpace(in.Text) != ""
}

func (s *server) listenAccess(r *http.Request, in listenInput) (appSession, error) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return appSession{}, err
	}
	defer tx.Rollback()
	var a appSession
	if in.App == "home" {
		a.member, err = sessionMember(ctx, tx, r)
		a.App = in.App
	} else {
		a, err = s.appSession(ctx, tx, r, in.App)
		if err == nil {
			err = a.check()
		}
	}
	if err != nil {
		return a, err
	}
	if in.Source != "" {
		var ok bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active WHERE i.app=$1 AND i.id=$2 AND (i.owner=$3 OR i.audience<>'private') AND ($1<>'diary' OR (i.owner=$3 AND i.audience='private' AND i.kind='entry')))`, in.App, in.Source, a.ID).Scan(&ok)
		if err != nil {
			return a, err
		}
		if !ok {
			return a, missing
		}
	}
	return a, tx.Commit()
}

var listenClient = &http.Client{Timeout: 21 * time.Second}

type listenCursor struct {
	Anchor   string `json:"anchor"`
	App      string `json:"app"`
	Source   string `json:"source"`
	Content  string `json:"content"`
	At       *int   `json:"at"`
	Offset   int    `json:"offsetMs"`
	Voice    string `json:"voice"`
	PlayedAt int64  `json:"playedAt"`
}

func (s *server) registerNarration(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/listen-position", func(w http.ResponseWriter, r *http.Request) {
		var in listenCursor
		if decode(r, &in) != nil || in.Source == "" || len(in.Source) > 128 || len(in.Content) != 64 || (in.App != "learning" && in.App != "diary") || (in.At != nil && (*in.At < 0 || *in.At > 10000000)) {
			fail(w, bad("Choose a valid narration position"))
			return
		}
		a, err := s.listenAccess(r, listenInput{App: in.App, Source: in.Source})
		if err != nil {
			fail(w, err)
			return
		}
		key, err := appProof(in.App, a.ID, "listen-position", in.Source+"|"+in.Content)
		if err != nil {
			fail(w, err)
			return
		}
		at := 0
		if (len(in.Anchor) != 0 && (len(in.Anchor) != 128 || strings.Trim(in.Anchor, "0123456789abcdef") != "")) || in.Offset < 0 || in.Offset > 600000 || len(in.Voice) > 40 || in.PlayedAt < 0 {
			fail(w, bad("Invalid playback checkpoint"))
			return
		}
		if in.At != nil {
			at = *in.At
			if now := time.Now().UnixMilli(); in.PlayedAt == 0 || in.PlayedAt > now {
				in.PlayedAt = now
			}
			_, err = s.db.ExecContext(r.Context(), `INSERT INTO lifeos_listen_position(member,app,item,proof,passage,offset_ms,voice,played_at,narration_anchor)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (member,proof) DO UPDATE SET passage=excluded.passage,
    offset_ms=excluded.offset_ms, voice=excluded.voice, played_at=excluded.played_at,narration_anchor=excluded.narration_anchor
    WHERE lifeos_listen_position.played_at<=excluded.played_at`, a.ID, in.App, in.Source, key, at, in.Offset, in.Voice, in.PlayedAt, in.Anchor)
		}
		if err == nil {
			err = s.db.QueryRowContext(r.Context(), `SELECT passage,offset_ms,voice,played_at,narration_anchor FROM lifeos_listen_position WHERE member=$1 AND proof=$2`, a.ID, key).Scan(&at, &in.Offset, &in.Voice, &in.PlayedAt, &in.Anchor)
			if errors.Is(err, sql.ErrNoRows) {
				err = nil
			}
		}
		if err != nil {
			fail(w, err)
			return
		}
		sendJSON(w, http.StatusOK, fields{"at": at, "offsetMs": in.Offset, "voice": in.Voice, "playedAt": in.PlayedAt, "anchor": in.Anchor})
	})
	mux.HandleFunc("POST /api/v1/listen", func(w http.ResponseWriter, r *http.Request) {
		var in listenInput
		if err := decode(r, &in); err != nil || !in.valid() {
			fail(w, bad("Choose a short English passage and a narrator"))
			return
		}
		data, err := s.listen(r, in)
		if err != nil {
			fail(w, err)
			return
		}
		sendJSON(w, http.StatusOK, data)
	})
}

func (s *server) listen(r *http.Request, in listenInput) (fields, error) {
	a, err := s.listenAccess(r, in)
	if err != nil {
		return nil, err
	}
	model := "kokoro-1"
	if in.Voice == "ljspeech" {
		model = "piper-ljspeech-medium-1"
	}
	key, err := appProof(a.App, a.ID, model, in.Source+"\x00"+in.Voice+"\x00"+in.Text)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	var encrypted []byte
	err = s.db.QueryRowContext(ctx, "SELECT clip FROM lifeos_listen WHERE member=$1 AND proof=$2", a.ID, key).Scan(&encrypted)
	if err == nil {
		clip, e := appSeal(a.App, a.ID, key, encrypted, false)
		if e != nil {
			return nil, e
		}
		return fields{"audio": clip, "cached": true}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	data, _ := json.Marshal(fields{"key": key, "text": in.Text, "voice": in.Voice, "background": in.Background})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, env("LIFEOS_LISTEN", "http://lifeos-listen:8091")+"/render", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := listenClient.Do(req)
	if err != nil {
		return nil, problem{503, "Narration is offline. Use an installed English voice pack or try again."}
	}
	defer resp.Body.Close()
	if resp.StatusCode == 202 || resp.StatusCode == 429 {
		return fields{"pending": true, "busy": resp.StatusCode == 429}, nil
	}
	if resp.StatusCode != 200 {
		return nil, problem{503, "Could not prepare this passage. Try again."}
	}
	clip, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil || len(clip) < 64 || len(clip) >= 2<<20 {
		return nil, problem{503, "Incomplete narration. Try again."}
	}
	// Never hold the database session while the CPU worker is rendering.
	refreshed, err := s.listenAccess(r, in)
	if err != nil {
		return nil, err
	}
	if refreshed.ID != a.ID {
		return nil, forbidden
	}
	encrypted, err = appSeal(a.App, a.ID, key, clip, true)
	if err != nil {
		return nil, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO lifeos_listen(member,app,item,proof,clip)
    VALUES($1,$2,NULLIF($3,''),$4,$5) ON CONFLICT DO NOTHING`, a.ID, a.App, in.Source, key, encrypted)
	if err != nil {
		return nil, err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM lifeos_listen WHERE member=$1 AND proof IN
 (SELECT proof FROM lifeos_listen WHERE member=$1 ORDER BY created DESC OFFSET 1536)`, a.ID)
	if err != nil {
		return nil, err
	}
	return fields{"audio": clip}, nil
}

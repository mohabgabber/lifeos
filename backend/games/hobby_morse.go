package games

import (
	"encoding/base64"
	"golang.org/x/net/websocket"
	"lifeos/backend/internal/platform"
	"net/http"
	"strings"
)

const morseSchema = `
CREATE TABLE IF NOT EXISTS hobby_morse (
 id bigserial PRIMARY KEY, sender text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 recipient text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 nonce text NOT NULL, signal bytea NOT NULL, live boolean NOT NULL,
 stamp timestamptz NOT NULL DEFAULT clock_timestamp(), seen boolean NOT NULL DEFAULT false,
 CHECK(sender<>recipient), UNIQUE(sender,nonce)
);
CREATE INDEX IF NOT EXISTS morse_threads ON hobby_morse(least(sender,recipient),greatest(sender,recipient),id DESC);
CREATE INDEX IF NOT EXISTS morse_pending ON hobby_morse(recipient,sender) WHERE NOT seen;
`

// A phone's background service holds only a revocable notification capability.
// It cannot open Hobbies, fetch messages, or answer a call.
func morseAlerts(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	tx, e := s.Db.BeginTx(r.Context(), nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	a, e := s.AppSession(r.Context(), tx, r, "hobbies")
	if e != nil {
		return nil, e
	}
	if !a.Allowed {
		return nil, platform.Forbidden
	}
	b, e := platform.AppSeal("hobbies", "alerts", "wire-bell", []byte(a.Session), true)
	if e != nil {
		return nil, e
	}
	return platform.Fields{"key": base64.RawURLEncoding.EncodeToString(b)}, nil
}

func morseSocket(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	origin := r.Header.Get("Origin")
	bell := r.URL.Query().Get("bell") == "1"
	key, capability := strings.CutPrefix(r.Header.Get("Authorization"), "Morse ")
	if capability && !bell {
		return nil, platform.Forbidden
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || r.Header.Get("Sec-WebSocket-Version") != "13" ||
		(origin != "" && origin != s.Origin) || (origin == "" && !capability && !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ")) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return nil, platform.Forbidden
	}
	tx, e := s.Db.BeginTx(r.Context(), nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var a platform.AppSession
	if capability {
		if len(key) > 256 {
			return nil, platform.Forbidden
		}
		raw, err := base64.RawURLEncoding.DecodeString(key)
		if err != nil {
			return nil, platform.Forbidden
		}
		token, err := platform.AppSeal("hobbies", "alerts", "wire-bell", raw, false)
		if err != nil {
			return nil, platform.Forbidden
		}
		a.Session = string(token)
		a.App = "hobbies"
		if tx.QueryRowContext(r.Context(), "SELECT m.id,m.role FROM sessions s JOIN members m ON m.id=s.member AND m.active WHERE s.digest=$1 AND s.expires>now()", a.Session).Scan(&a.ID, &a.Role) != nil {
			return nil, platform.Unauthenticated
		}
		a, e = s.AppPolicy(r.Context(), tx, a)
	} else {
		a, e = s.AppSession(r.Context(), tx, r, "hobbies")
	}
	if e != nil {
		return nil, e
	}
	if !a.Allowed {
		return nil, platform.Forbidden
	}
	if !bell {
		if e = a.Check(); e != nil {
			return nil, e
		}
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	srv := websocket.Server{Handler: func(ws *websocket.Conn) {
		p := &platform.WirePeer{S: s, Ws: ws, Id: a.ID, Session: a.Session, Bell: bell, Out: make(chan platform.Fields, 80), Done: make(chan struct{})}
		ws.MaxPayloadBytes = 4096
		if !s.Wires.Join(p) {
			return
		}
		defer s.Wires.Leave(p)
		defer p.Stop()
		go p.Write()
		if capability {
			if p.CatchUp(r.Context()) != nil {
				return
			}
		}
		p.Read()
	}}
	srv.ServeHTTP(w, r)
	return nil, nil
}

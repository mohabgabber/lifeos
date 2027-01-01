package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const cinemaRoot = "/api/v1/cinema/"

var cinemaLocked = problem{423, "Unlock Cinema to continue"}

func (s *server) cinemaRoutes(register func(string, endpoint)) {
	for _, action := range []string{"access", "policy", "unlock", "pin", "lock", "challenge", "create", "recover", "enter", "leave"} {
		register("POST "+cinemaRoot+action, s.cinemaSecurity)
	}
	for _, action := range []string{"room", "layout", "thumbnail", "captions", "library", "youtube", "begin", "chunk", "finish", "metadata", "collection", "cover", "catalog", "progress", "remove", "restore", "erase", "delete", "stream", "clear", "lease", "sources", "preview", "pull"} {
		register("POST "+cinemaRoot+action, s.cinemaRequest)
	}
	register("GET "+cinemaRoot+"play/{token}", s.streamCinema)
	register("GET "+cinemaRoot+"play/{token}/{file}", s.cinemaPlaylist)
	register("POST "+cinemaRoot+"render", s.cinemaRequest)
	register("POST "+cinemaRoot+"transfers", s.cinemaRequest)
}

type cinemaActor struct {
	member
	session, proof             string
	quota, age                 int
	enabled, protected, locked bool
	expires                    time.Time
}

func (a cinemaActor) hidden() bool { return a.proof != "" }

func cinemaMember(ctx context.Context, tx *sql.Tx, r *http.Request) (cinemaActor, error) {
	me, err := sessionMember(ctx, tx, r)
	a := cinemaActor{member: me, session: sessionDigest(r)}
	if err != nil {
		return a, err
	}
	var until sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT coalesce(p.enabled,true),CASE WHEN p.unlimited THEN 0 ELSE coalesce(p.quota_mb,0) END,coalesce(p.max_age,CASE WHEN l.restricted THEN 12 ELSE 18 END),
 coalesce(l.restricted,false),EXISTS(SELECT FROM lifeos_app_lock WHERE member=m.id AND app='cinema'),
 (SELECT expires FROM lifeos_app_grant WHERE session_key=$2 AND member=m.id AND app='cinema' AND expires>clock_timestamp())
 FROM members m LEFT JOIN cinema_access p ON p.member=m.id LEFT JOIN lifeos_access l ON l.member=m.id WHERE m.id=$1`, a.ID, a.session).Scan(&a.enabled, &a.quota, &a.age, &a.Restricted, &a.protected, &until)
	if err != nil {
		return a, err
	}
	a.locked = a.protected && !until.Valid
	a.expires = until.Time
	if me.Role == "owner" {
		a.enabled = true
		a.age = 18
		a.quota = 0
	}
	return a, nil
}

func (a *cinemaActor) authorize(ctx context.Context, tx *sql.Tx, proof string) error {
	if !a.enabled {
		return forbidden
	}
	if a.locked {
		return cinemaLocked
	}
	if proof == "" {
		return nil
	}
	if a.Restricted || a.age < 18 {
		return forbidden
	}
	var until time.Time
	err := tx.QueryRowContext(ctx, `SELECT expires FROM cinema_grant WHERE session_key=$1 AND member=$2 AND proof=$3 AND expires>clock_timestamp() FOR SHARE`, a.session, a.ID, proof).Scan(&until)
	if errors.Is(err, sql.ErrNoRows) {
		return cinemaLocked
	}
	if err != nil {
		return err
	}
	a.proof = proof
	if a.expires.IsZero() || until.Before(a.expires) {
		a.expires = until
	}
	return nil
}

func cinemaMAC(id, purpose, value string) ([]byte, error) {
	key, err := securityKey("cinema/" + purpose + "/" + id)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(value))
	return mac.Sum(nil), nil
}

// Even a database-only backup cannot expose file contents, names, searches or
// viewing history. The operator with the live server key can decrypt objects.
func cinemaCrypt(id string, hidden bool, context string, data []byte, seal bool) ([]byte, error) {
	space := "library/"
	if hidden {
		space = "personal/"
	}
	key, err := securityKey("cinema/content/" + space + id)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	if seal {
		return box.Seal(nil, nil, data, []byte(context)), nil
	}
	return box.Open(nil, nil, data, []byte(context))
}

type cinemaAccessInput struct {
	Sequence string `json:"sequence"`
	PIN      string `json:"pin"`
	Confirm  string `json:"confirmation"`
	Password string `json:"currentPassword"`
	Code     string `json:"code"`
	Recovery string `json:"recovery"`
	Target   string `json:"member"`
	Quota    int    `json:"quotaMB"`
	Age      int    `json:"age"`
	Enabled  bool   `json:"enabled"`
	Version  int    `json:"version"`
}

func revokeCinema(ctx context.Context, tx *sql.Tx, session string, full bool) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM cinema_grant WHERE session_key=$1", session); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM cinema_streams WHERE session_key=$1 AND ($2 OR proof<>'')", session, full); err != nil {
		return err
	}
	if full {
		_, err := tx.ExecContext(ctx, "DELETE FROM lifeos_app_grant WHERE session_key=$1 AND app='cinema'", session)
		return err
	}
	return nil
}
func (s *server) cinemaSecurity(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	action := strings.TrimPrefix(r.URL.Path, cinemaRoot)
	var in cinemaAccessInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	// Count guesses independently of the operation's transaction and all other
	// devices. No pattern, prefix, PIN or title is stored in the limits table.
	if action != "access" && action != "leave" && action != "lock" {
		var id string
		if err := s.db.QueryRowContext(ctx, "SELECT member FROM sessions WHERE digest=$1 AND expires>now()", sessionDigest(r)).Scan(&id); err != nil {
			return nil, unauthenticated
		}
		max := 6
		if action == "challenge" {
			max = 600
		}
		if action == "policy" {
			max = 60
		}
		if err := s.limit(ctx, "cinema/"+action+"/"+id, max); err != nil {
			return nil, err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if action != "challenge" && action != "access" {
		if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,112))", sessionDigest(r)); err != nil {
			return nil, err
		}
	}
	a, err := cinemaMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if action == "leave" || action == "lock" {
		if err = revokeCinema(ctx, tx, a.session, action == "lock"); err != nil {
			return nil, err
		}
		return done, tx.Commit()
	}
	if !a.enabled {
		return nil, forbidden
	}
	if action == "access" {
		res := map[string]any{"pinEnabled": a.protected, "locked": a.locked, "age": a.age, "quotaMB": a.quota, "restricted": a.Restricted, "owner": a.Role == "owner", "member": a.ID}
		var sessionUntil time.Time
		if err = tx.QueryRowContext(ctx, "SELECT expires FROM sessions WHERE digest=$1", a.session).Scan(&sessionUntil); err != nil {
			return nil, err
		}
		res["sessionUntil"] = sessionUntil
		if !a.expires.IsZero() {
			res["expiresAt"] = a.expires
		}
		if a.Role == "owner" && !a.locked {
			rows, err := tx.QueryContext(ctx, `SELECT m.id,m.name,coalesce(p.enabled,true),CASE WHEN p.unlimited THEN 0 ELSE coalesce(p.quota_mb,0) END,coalesce(p.max_age,CASE WHEN l.restricted THEN 12 ELSE 18 END),coalesce(p.version,0)
 FROM members m LEFT JOIN cinema_access p ON p.member=m.id LEFT JOIN lifeos_access l ON l.member=m.id WHERE m.active AND m.id<>$1 ORDER BY m.name`, a.ID)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			policies := []any{}
			for rows.Next() {
				var id, name string
				var enabled bool
				var quota, age, version int
				if err = rows.Scan(&id, &name, &enabled, &quota, &age, &version); err != nil {
					return nil, err
				}
				policies = append(policies, map[string]any{"member": id, "name": name, "enabled": enabled, "quotaMB": quota, "age": age, "version": version})
			}
			if err = rows.Err(); err != nil {
				return nil, err
			}
			res["members"] = policies
		}
		return res, nil
	}
	if a.locked && action != "unlock" && action != "pin" {
		return nil, cinemaLocked
	}
	if action == "policy" {
		if a.Role != "owner" || in.Target == a.ID {
			return nil, forbidden
		}
		if in.Age < 0 || in.Age > 18 || in.Quota < 0 || in.Quota > 1048576 {
			return nil, bad("Check age and storage allowance")
		}
		result, e := tx.ExecContext(ctx, `INSERT INTO cinema_access(member,enabled,max_age,quota_mb,unlimited)
 SELECT id,$2,$3,greatest(1,$4::int),$4::int=0 FROM members WHERE active AND id=$1 AND ($5::int=0 OR EXISTS(SELECT FROM cinema_access WHERE member=$1))
 ON CONFLICT(member) DO UPDATE SET enabled=$2,max_age=$3,quota_mb=excluded.quota_mb,unlimited=excluded.unlimited,version=cinema_access.version+1 WHERE cinema_access.version=$5`, in.Target, in.Enabled, in.Age, in.Quota, in.Version)
		if e != nil {
			return nil, e
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return nil, problem{409, "Refresh the member's access settings"}
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM cinema_grant WHERE member=$1", in.Target); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM cinema_streams WHERE session_key IN (SELECT digest FROM sessions WHERE member=$1)", in.Target); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_app_grant WHERE member=$1 AND app='cinema'", in.Target); err != nil {
			return nil, err
		}
		if err = householdEvent(ctx, tx, a.ID, "cinema-access", in.Target); err != nil {
			return nil, err
		}
		return done, tx.Commit()
	}
	if action == "create" || action == "pin" || action == "recover" {
		var hash string
		if err = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", a.ID).Scan(&hash); err != nil {
			return nil, err
		}
		if !passwordValid(in.Password) || !s.matches(in.Password, hash) {
			return nil, bad("Check your password")
		}
		if err = s.verifyFactor(ctx, tx, a.ID, in.Code); err != nil {
			return nil, err
		}
		if in.PIN != in.Confirm {
			return nil, bad("Enter the same PIN twice")
		}
		if in.PIN != "" || action != "pin" {
			if len(in.PIN) < 6 || len(in.PIN) > 12 || strings.Trim(in.PIN, "0123456789") != "" {
				return nil, bad("Choose a PIN of 6 to 12 digits")
			}
		}
	}
	if action == "pin" || action == "unlock" {
		material, e := cinemaMAC(a.ID, "app", in.PIN)
		if e != nil {
			return nil, e
		}
		pin := base64.RawStdEncoding.EncodeToString(material)
		if action == "pin" {
			if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_app_lock WHERE member=$1 AND app='cinema'", a.ID); err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM cinema_streams WHERE session_key IN (SELECT digest FROM sessions WHERE member=$1)", a.ID); err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM cinema_grant WHERE member=$1", a.ID); err != nil {
				return nil, err
			}
			if in.PIN == "" {
				return done, tx.Commit()
			}
			var existing string
			e := tx.QueryRowContext(ctx, "SELECT pin FROM cinema_private WHERE member=$1", a.ID).Scan(&existing)
			if e != nil && !errors.Is(e, sql.ErrNoRows) {
				return nil, e
			}
			if e == nil {
				other, err := cinemaMAC(a.ID, "hidden", in.PIN)
				if err != nil {
					return nil, err
				}
				if s.matches(base64.RawStdEncoding.EncodeToString(other), existing) {
					return nil, bad("Choose a different PIN")
				}
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO lifeos_app_lock(member,app,verifier) VALUES($1,'cinema',$2)", a.ID, s.hash(pin, randomID())); err != nil {
				return nil, err
			}
		} else {
			var hash string
			if err = tx.QueryRowContext(ctx, "SELECT verifier FROM lifeos_app_lock WHERE member=$1 AND app='cinema' FOR SHARE", a.ID).Scan(&hash); err != nil {
				return nil, err
			}
			if !s.matches(pin, hash) {
				return nil, bad("Check your Cinema PIN")
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO lifeos_app_grant(session_key,member,app,expires) VALUES($1,$2,'cinema',clock_timestamp()+interval '30 minutes')
 ON CONFLICT(session_key,app) DO UPDATE SET expires=excluded.expires`, a.session, a.ID)
		if err != nil {
			return nil, err
		}
		return done, tx.Commit()
	}
	if a.Restricted || a.age < 18 {
		return map[string]bool{"match": false}, nil
	}
	if len(in.Sequence) > 256 {
		return nil, bad("Choose a shorter sequence")
	}
	pattern, err := cinemaMAC(a.ID, "sequence", in.Sequence)
	if err != nil {
		return nil, err
	}
	var stored, backup []byte
	var verifier string
	err = tx.QueryRowContext(ctx, "SELECT pattern,pin,recovery FROM cinema_private WHERE member=$1 FOR SHARE", a.ID).Scan(&stored, &verifier, &backup)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	match := hmac.Equal(pattern, stored)
	if action == "challenge" {
		return map[string]bool{"match": match}, nil
	}
	material, err := cinemaMAC(a.ID, "hidden", in.PIN)
	if err != nil {
		return nil, err
	}
	pin := base64.RawStdEncoding.EncodeToString(material)
	if action == "create" || action == "recover" {
		if utf8.RuneCountInString(in.Sequence) < 6 || strings.TrimSpace(in.Sequence) == "" {
			return nil, bad("Use at least six characters")
		}
		if action == "recover" {
			code, e := cinemaMAC(a.ID, "recovery", in.Recovery)
			if e != nil {
				return nil, e
			}
			if !hmac.Equal(backup, code) {
				return nil, forbidden
			}
		} else if len(stored) > 0 {
			return nil, problem{409, "Use your recovery key to replace existing credentials"}
		}
		if a.protected {
			appKey, e := cinemaMAC(a.ID, "app", in.PIN)
			if e != nil {
				return nil, e
			}
			var appHash string
			if err = tx.QueryRowContext(ctx, "SELECT verifier FROM lifeos_app_lock WHERE member=$1 AND app='cinema'", a.ID).Scan(&appHash); err != nil {
				return nil, err
			}
			if s.matches(base64.RawStdEncoding.EncodeToString(appKey), appHash) {
				return nil, bad("Choose a different PIN")
			}
		}
		recovery := randomID()
		encrypted, e := cinemaMAC(a.ID, "recovery", recovery)
		if e != nil {
			return nil, e
		}
		if action == "create" {
			_, err = tx.ExecContext(ctx, "INSERT INTO cinema_private VALUES($1,$2,$3,$4)", a.ID, pattern, s.hash(pin, randomID()), encrypted)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE cinema_private SET pattern=$2,pin=$3,recovery=$4 WHERE member=$1 AND recovery=$5", a.ID, pattern, s.hash(pin, randomID()), encrypted, backup)
		}
		if err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM cinema_grant WHERE member=$1", a.ID); err != nil {
			return nil, err
		}
		return map[string]string{"recovery": recovery}, tx.Commit()
	}
	if action != "enter" || !match || !s.matches(pin, verifier) {
		return nil, bad("Check your PIN")
	}
	grant := randomID()
	var until time.Time
	err = tx.QueryRowContext(ctx, `INSERT INTO cinema_grant(session_key,member,proof,expires) SELECT digest,member,$3,expires FROM sessions WHERE digest=$1 AND member=$2 AND expires>clock_timestamp()
 ON CONFLICT(session_key) DO UPDATE SET proof=excluded.proof,expires=excluded.expires RETURNING expires`, a.session, a.ID, digest(grant)).Scan(&until)
	if err != nil {
		return nil, err
	}
	if !a.expires.IsZero() && a.expires.Before(until) {
		until = a.expires
	}
	return map[string]any{"grant": grant, "expiresAt": until}, tx.Commit()
}

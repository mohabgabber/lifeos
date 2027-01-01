package cinema

import (
	"crypto/hmac"
	"database/sql"
	"encoding/base64"
	"errors"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/household"
	identitymodel "lifeos/backend/identity/model"
	"lifeos/backend/internal/platform"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

func CinemaRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	for _, action := range []string{"access", "policy", "unlock", "pin", "lock", "challenge", "create", "recover", "enter", "leave"} {
		register("POST "+cinemamodel.CinemaRoot+action, platform.BindEndpoint(s, cinemaSecurity))
	}
	for _, action := range []string{"room", "layout", "thumbnail", "captions", "library", "youtube", "begin", "chunk", "finish", "metadata", "collection", "cover", "catalog", "progress", "remove", "restore", "erase", "delete", "stream", "clear", "lease", "sources", "preview", "pull"} {
		register("POST "+cinemamodel.CinemaRoot+action, platform.BindEndpoint(s, cinemaRequest))
	}
	register("GET "+cinemamodel.CinemaRoot+"play/{token}", platform.BindEndpoint(s, cinemamodel.StreamCinema))
	register("GET "+cinemamodel.CinemaRoot+"play/{token}/{file}", platform.BindEndpoint(s, cinemamodel.CinemaPlaylist))
	register("POST "+cinemamodel.CinemaRoot+"render", platform.BindEndpoint(s, cinemaRequest))
	register("POST "+cinemamodel.CinemaRoot+"transfers", platform.BindEndpoint(s, cinemaRequest))
}

func cinemaSecurity(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	action := strings.TrimPrefix(r.URL.Path, cinemamodel.CinemaRoot)
	var in cinemamodel.CinemaAccessInput
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	// Count guesses independently of the operation's transaction and all other
	// devices. No pattern, prefix, PIN or title is stored in the limits table.
	if action != "access" && action != "leave" && action != "lock" {
		var id string
		if err := s.Db.QueryRowContext(ctx, "SELECT member FROM sessions WHERE digest=$1 AND expires>now()", platform.SessionDigest(r)).Scan(&id); err != nil {
			return nil, platform.Unauthenticated
		}
		max := 6
		if action == "challenge" {
			max = 600
		}
		if action == "policy" {
			max = 60
		}
		if err := s.Limit(ctx, "cinema/"+action+"/"+id, max); err != nil {
			return nil, err
		}
	}
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if action != "challenge" && action != "access" {
		if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,112))", platform.SessionDigest(r)); err != nil {
			return nil, err
		}
	}
	a, err := cinemamodel.CinemaMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if action == "leave" || action == "lock" {
		if err = cinemamodel.RevokeCinema(ctx, tx, a.Session, action == "lock"); err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	}
	if !a.Enabled {
		return nil, platform.Forbidden
	}
	if action == "access" {
		res := map[string]any{"pinEnabled": a.Protected, "locked": a.Locked, "age": a.Age, "quotaMB": a.Quota, "restricted": a.Restricted, "owner": a.Role == "owner", "member": a.ID}
		var sessionUntil time.Time
		if err = tx.QueryRowContext(ctx, "SELECT expires FROM sessions WHERE digest=$1", a.Session).Scan(&sessionUntil); err != nil {
			return nil, err
		}
		res["sessionUntil"] = sessionUntil
		if !a.Expires.IsZero() {
			res["expiresAt"] = a.Expires
		}
		if a.Role == "owner" && !a.Locked {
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
	if a.Locked && action != "unlock" && action != "pin" {
		return nil, cinemamodel.CinemaLocked
	}
	if action == "policy" {
		if a.Role != "owner" || in.Target == a.ID {
			return nil, platform.Forbidden
		}
		if in.Age < 0 || in.Age > 18 || in.Quota < 0 || in.Quota > 1048576 {
			return nil, platform.Bad("Check age and storage allowance")
		}
		result, e := tx.ExecContext(ctx, `INSERT INTO cinema_access(member,enabled,max_age,quota_mb,unlimited)
 SELECT id,$2,$3,greatest(1,$4::int),$4::int=0 FROM members WHERE active AND id=$1 AND ($5::int=0 OR EXISTS(SELECT FROM cinema_access WHERE member=$1))
 ON CONFLICT(member) DO UPDATE SET enabled=$2,max_age=$3,quota_mb=excluded.quota_mb,unlimited=excluded.unlimited,version=cinema_access.version+1 WHERE cinema_access.version=$5`, in.Target, in.Enabled, in.Age, in.Quota, in.Version)
		if e != nil {
			return nil, e
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return nil, platform.Problem{Code: 409, Text: "Refresh the member's access settings"}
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
		if err = household.HouseholdEvent(ctx, tx, a.ID, "cinema-access", in.Target); err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	}
	if action == "create" || action == "pin" || action == "recover" {
		var hash string
		if err = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", a.ID).Scan(&hash); err != nil {
			return nil, err
		}
		if !platform.PasswordValid(in.Password) || !s.Matches(in.Password, hash) {
			return nil, platform.Bad("Check your password")
		}
		if err = identitymodel.VerifyFactor(s, ctx, tx, a.ID, in.Code); err != nil {
			return nil, err
		}
		if in.PIN != in.Confirm {
			return nil, platform.Bad("Enter the same PIN twice")
		}
		if in.PIN != "" || action != "pin" {
			if len(in.PIN) < 6 || len(in.PIN) > 12 || strings.Trim(in.PIN, "0123456789") != "" {
				return nil, platform.Bad("Choose a PIN of 6 to 12 digits")
			}
		}
	}
	if action == "pin" || action == "unlock" {
		material, e := cinemamodel.CinemaMAC(a.ID, "app", in.PIN)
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
				return platform.Done, tx.Commit()
			}
			var existing string
			e := tx.QueryRowContext(ctx, "SELECT pin FROM cinema_private WHERE member=$1", a.ID).Scan(&existing)
			if e != nil && !errors.Is(e, sql.ErrNoRows) {
				return nil, e
			}
			if e == nil {
				other, err := cinemamodel.CinemaMAC(a.ID, "hidden", in.PIN)
				if err != nil {
					return nil, err
				}
				if s.Matches(base64.RawStdEncoding.EncodeToString(other), existing) {
					return nil, platform.Bad("Choose a different PIN")
				}
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO lifeos_app_lock(member,app,verifier) VALUES($1,'cinema',$2)", a.ID, s.Hash(pin, platform.RandomID())); err != nil {
				return nil, err
			}
		} else {
			var hash string
			if err = tx.QueryRowContext(ctx, "SELECT verifier FROM lifeos_app_lock WHERE member=$1 AND app='cinema' FOR SHARE", a.ID).Scan(&hash); err != nil {
				return nil, err
			}
			if !s.Matches(pin, hash) {
				return nil, platform.Bad("Check your Cinema PIN")
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO lifeos_app_grant(session_key,member,app,expires) VALUES($1,$2,'cinema',clock_timestamp()+interval '30 minutes')
 ON CONFLICT(session_key,app) DO UPDATE SET expires=excluded.expires`, a.Session, a.ID)
		if err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	}
	if a.Restricted || a.Age < 18 {
		return map[string]bool{"match": false}, nil
	}
	if len(in.Sequence) > 256 {
		return nil, platform.Bad("Choose a shorter sequence")
	}
	pattern, err := cinemamodel.CinemaMAC(a.ID, "sequence", in.Sequence)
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
	material, err := cinemamodel.CinemaMAC(a.ID, "hidden", in.PIN)
	if err != nil {
		return nil, err
	}
	pin := base64.RawStdEncoding.EncodeToString(material)
	if action == "create" || action == "recover" {
		if utf8.RuneCountInString(in.Sequence) < 6 || strings.TrimSpace(in.Sequence) == "" {
			return nil, platform.Bad("Use at least six characters")
		}
		if action == "recover" {
			code, e := cinemamodel.CinemaMAC(a.ID, "recovery", in.Recovery)
			if e != nil {
				return nil, e
			}
			if !hmac.Equal(backup, code) {
				return nil, platform.Forbidden
			}
		} else if len(stored) > 0 {
			return nil, platform.Problem{Code: 409, Text: "Use your recovery key to replace existing credentials"}
		}
		if a.Protected {
			appKey, e := cinemamodel.CinemaMAC(a.ID, "app", in.PIN)
			if e != nil {
				return nil, e
			}
			var appHash string
			if err = tx.QueryRowContext(ctx, "SELECT verifier FROM lifeos_app_lock WHERE member=$1 AND app='cinema'", a.ID).Scan(&appHash); err != nil {
				return nil, err
			}
			if s.Matches(base64.RawStdEncoding.EncodeToString(appKey), appHash) {
				return nil, platform.Bad("Choose a different PIN")
			}
		}
		recovery := platform.RandomID()
		encrypted, e := cinemamodel.CinemaMAC(a.ID, "recovery", recovery)
		if e != nil {
			return nil, e
		}
		if action == "create" {
			_, err = tx.ExecContext(ctx, "INSERT INTO cinema_private VALUES($1,$2,$3,$4)", a.ID, pattern, s.Hash(pin, platform.RandomID()), encrypted)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE cinema_private SET pattern=$2,pin=$3,recovery=$4 WHERE member=$1 AND recovery=$5", a.ID, pattern, s.Hash(pin, platform.RandomID()), encrypted, backup)
		}
		if err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM cinema_grant WHERE member=$1", a.ID); err != nil {
			return nil, err
		}
		return map[string]string{"recovery": recovery}, tx.Commit()
	}
	if action != "enter" || !match || !s.Matches(pin, verifier) {
		return nil, platform.Bad("Check your PIN")
	}
	grant := platform.RandomID()
	var until time.Time
	err = tx.QueryRowContext(ctx, `INSERT INTO cinema_grant(session_key,member,proof,expires) SELECT digest,member,$3,expires FROM sessions WHERE digest=$1 AND member=$2 AND expires>clock_timestamp()
 ON CONFLICT(session_key) DO UPDATE SET proof=excluded.proof,expires=excluded.expires RETURNING expires`, a.Session, a.ID, platform.Digest(grant)).Scan(&until)
	if err != nil {
		return nil, err
	}
	if !a.Expires.IsZero() && a.Expires.Before(until) {
		until = a.Expires
	}
	return map[string]any{"grant": grant, "expiresAt": until}, tx.Commit()
}

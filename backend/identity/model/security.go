package model

import (
	platformpkg "lifeos/backend/internal/platform"
	"net/http"
	"strings"
)

func Security(s *platformpkg.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	key := platformpkg.SessionDigest(r)
	action := strings.TrimPrefix(r.URL.Path, "/api/v1/security/")
	write := r.Method == http.MethodPost
	var input platformpkg.SecurityInput
	if write {
		if err := platformpkg.Decode(r, &input); err != nil {
			return nil, err
		}
		if action != "lock" {
			if err := s.Limit(ctx, "security:"+key, 24); err != nil {
				return nil, err
			}
		}
	}
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if write {
		// Take locks in the same order as household and session management.
		if _, err = tx.ExecContext(ctx, "SELECT singleton FROM household FOR UPDATE"); err != nil {
			return nil, err
		}
	}
	me, err := platformpkg.SessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if !write {
		return platformpkg.SecurityInfo(ctx, tx, me, key)
	}
	if action == "lock" {
		if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_app_grant WHERE session_key=$1 AND app='finance'", key); err != nil {
			return nil, err
		}
		return platformpkg.Done, tx.Commit()
	}
	result := any(platformpkg.Done)
	if action != "unlock" || input.Password != "" {
		var hash string
		if err = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", me.ID).Scan(&hash); err != nil {
			return nil, err
		}
		if !platformpkg.PasswordValid(input.Password) || !s.Matches(input.Password, hash) {
			return nil, platformpkg.Bad("Check the current password")
		}
		if action != "totp/confirm" && action != "unlock" {
			if err = VerifyFactor(s, ctx, tx, me.ID, input.Code); err != nil {
				return nil, err
			}
		}
	}
	switch action {
	case "pin", "unlock":
		if err = s.ChangeFinanceLock(ctx, tx, me.ID, key, action, input); err != nil {
			return nil, err
		}
	case "revoke":
		if input.ID == "all" {
			_, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE member=$1", me.ID)
		} else {
			var victim string
			rows, e := tx.QueryContext(ctx, "SELECT digest FROM sessions WHERE member=$1 AND digest<>$2", me.ID, key)
			if e != nil {
				return nil, e
			}
			for rows.Next() {
				var candidate string
				if e = rows.Scan(&candidate); e != nil {
					rows.Close()
					return nil, e
				}
				if platformpkg.DeviceID(candidate) == input.ID {
					victim = candidate
				}
			}
			rows.Close()
			if e = rows.Err(); e != nil {
				return nil, e
			}
			if victim == "" {
				return nil, platformpkg.Missing
			}
			_, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE digest=$1 AND member=$2", victim, me.ID)
		}
	case "totp/start", "totp/confirm", "totp/disable":
		result, err = changeAuthenticator(s, ctx, tx, me, key, action, input.Code)
	default:
		return nil, platformpkg.Missing
	}
	if err != nil {
		return nil, err
	}
	if err = platformpkg.SecurityAudit(ctx, tx, me.ID, action, key); err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

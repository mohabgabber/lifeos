package service

import (
	"database/sql"
	"errors"
	identitymodel "lifeos/backend/identity/model"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	"net/http"
	"strings"
)

func ProfileRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	register("GET "+profilemodel.ProfileRoot, platform.BindEndpoint(s, profileRequest))
	register("GET "+profilemodel.ProfileRoot+"/avatar", platform.BindEndpoint(s, profileRequest))
	for _, path := range []string{"avatar", "email/start", "email/cancel", "email/confirm"} {
		register("POST "+profilemodel.ProfileRoot+"/"+path, platform.BindEndpoint(s, profileRequest))
	}
}

func profileRequest(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	write := r.Method == http.MethodPost
	action := strings.TrimPrefix(r.URL.Path, profilemodel.ProfileRoot+"/")
	session := platform.SessionDigest(r)
	var input profilemodel.ProfileInput
	if write {
		bucket := "security:" + session
		if action == "email/confirm" {
			bucket = "email-change:" + identitymodel.Peer(s, r)
		}
		if err := s.Limit(ctx, bucket, 24); err != nil {
			return nil, err
		}
		if err := platform.Decode(r, &input); err != nil {
			return nil, err
		}
	}
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if write {
		if _, err = tx.ExecContext(ctx, "SELECT singleton FROM household FOR UPDATE"); err != nil {
			return nil, err
		}
	}
	if action == "email/confirm" {
		if err = profilemodel.ConfirmProfileEmail(s, ctx, tx, strings.TrimSpace(input.Token)); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return platform.Done, nil
	}
	me, err := platform.SessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if !write && action == "avatar" {
		var data []byte
		if err = tx.QueryRowContext(ctx, `SELECT data FROM lifeos_avatar WHERE member=$1 AND data IS NOT NULL`, me.ID).Scan(&data); err != nil {
			return nil, err
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		_, err = w.Write(data)
		return nil, err
	}
	if write {
		var hash string
		if err = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", me.ID).Scan(&hash); err != nil {
			return nil, err
		}
		if !platform.PasswordValid(input.Password) || !s.Matches(input.Password, hash) {
			return nil, platform.Bad("Check the current password")
		}
		if err = identitymodel.VerifyFactor(s, ctx, tx, me.ID, input.Code); err != nil {
			return nil, err
		}
		switch action {
		case "avatar":
			if (input.Image != "") == input.Remove {
				return nil, platform.Bad("Choose a profile image or remove the existing image")
			}
			var jpeg []byte
			if !input.Remove {
				if jpeg, err = profilemodel.ProfileAvatar(input.Image); err != nil {
					return nil, err
				}
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO lifeos_avatar(member,data) VALUES($1,$2)
				ON CONFLICT(member) DO UPDATE SET data=excluded.data,version=lifeos_avatar.version+1`, me.ID, jpeg)
		case "email/start":
			err = profilemodel.StartProfileEmail(s, ctx, tx, me, input.Email)
		case "email/cancel":
			_, err = tx.ExecContext(ctx, "DELETE FROM lifeos_email_change WHERE member=$1", me.ID)
		default:
			return nil, platform.Missing
		}
		if err != nil {
			return nil, err
		}
		if err = platform.SecurityAudit(ctx, tx, me.ID, action, session); err != nil {
			return nil, err
		}
	}
	result := profilemodel.ProfileInfo{ID: me.ID, Name: me.Name, Email: me.Email}
	if err = tx.QueryRowContext(ctx, `SELECT data IS NOT NULL,version FROM lifeos_avatar WHERE member=$1`, me.ID).
		Scan(&result.HasAvatar, &result.AvatarVersion); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var change profilemodel.ProfileChange
	err = tx.QueryRowContext(ctx, `SELECT new_email,expires,delivery FROM lifeos_email_change
		WHERE member=$1 AND expires>clock_timestamp()`, me.ID).Scan(&change.Email, &change.ExpiresAt, &change.Delivery)
	if err == nil {
		result.Pending = &change
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return result, tx.Commit()
}

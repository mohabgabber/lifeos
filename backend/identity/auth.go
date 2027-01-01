package identity

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	householdpkg "lifeos/backend/household"
	identitymodel "lifeos/backend/identity/model"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	profileservice "lifeos/backend/profile/service"
	"lifeos/backend/routing"
	"net/http"
	"strings"
)

func Auth(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	route := strings.TrimPrefix(r.URL.Path, "/api/")
	if route == "logout" {
		_, err := s.Db.ExecContext(ctx, "DELETE FROM sessions WHERE digest=$1", platform.SessionDigest(r))
		s.Cookie(w, "", -1)
		return platform.Done, err
	}
	if err := s.Limit(ctx, "auth:"+identitymodel.Peer(s, r), 30); err != nil {
		return nil, err
	}
	var c platform.Credentials
	if err := platform.Decode(r, &c); err != nil {
		return nil, err
	}
	c.Email = strings.ToLower(strings.TrimSpace(c.Email))
	c.Name = strings.TrimSpace(c.Name)
	c.Household = strings.TrimSpace(c.Household)
	if route == "login" {
		if !platform.CleanEmail(c.Email) {
			return nil, platform.Bad("Enter a valid email")
		}
		if err := identitymodel.PasswordAttempt(s, ctx, w, c.Email); err != nil {
			return nil, err
		}
	}
	if route == "login" && !platform.PasswordValid(c.Password) {
		return nil, platform.Problem{Code: 401, Text: "Email or password is incorrect"}
	}
	if !platform.PasswordValid(c.Password) {
		return nil, platform.Bad("Use at least 12 characters and at most 256 bytes")
	}
	if (route == "join" || route == "setup") && !platform.CleanName(c.Name) {
		return nil, platform.Bad("Enter your name")
	}
	if route == "setup" {
		if c.Confirmation != "" && c.Password != c.Confirmation {
			return nil, platform.Bad("Passwords do not match")
		}
		if !platform.CleanName(c.Household) || !platform.CleanEmail(c.Email) || !finance.ValidCurrency(c.Currency) {
			return nil, platform.Bad("Check household name, email and currency")
		}
		if subtle.ConstantTimeCompare([]byte(c.SetupKey), []byte(s.SetupKey)) != 1 {
			return nil, platform.Forbidden
		}
	}
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Serialize link issuance and consumption with removal and profile changes.
	// Always lock the household before a member or link.
	if route == "join" {
		if _, err = tx.ExecContext(ctx, "SELECT singleton FROM household FOR SHARE"); err != nil {
			return nil, err
		}
	}
	id := platform.RandomID()
	switch route {
	case "login":
		var hash string
		err = tx.QueryRowContext(ctx, "SELECT id,hash FROM members WHERE email=$1 AND active FOR SHARE", c.Email).Scan(&id, &hash)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if !s.Matches(c.Password, hash) {
			return nil, platform.Problem{Code: 401, Text: "Email or password is incorrect"}
		}
	case "setup", "join":
		role := "member"
		var restricted bool
		enabled := true
		if route == "setup" {
			role = "owner"
			var fresh bool
			if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951082)"); err != nil {
				return nil, err
			}
			if err = tx.QueryRowContext(ctx, platform.FreshInstall).Scan(&fresh); err != nil {
				return nil, err
			}
			if !fresh {
				return nil, platform.Problem{Code: 409, Text: "This household already exists. Ask the owner for an invitation."}
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO household(name,currency) VALUES($1,$2)", c.Household, c.Currency); err != nil {
				return nil, err
			}
		} else {
			var link string
			err = tx.QueryRowContext(ctx, `SELECT l.id,l.email,coalesce(i.restricted,false),coalesce(i.finance_enabled,true) FROM links l
			 LEFT JOIN lifeos_invite i ON i.link=l.id WHERE l.digest=$1 AND l.kind='invite' AND l.expires>now() FOR UPDATE OF l`, platform.Digest(c.Token)).Scan(&link, &c.Email, &restricted, &enabled)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, platform.Bad("Invitation expired or already used")
			}
			if err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM links WHERE id=$1", link); err != nil {
				return nil, err
			}
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO members(id,email,name,hash,role) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(email) DO UPDATE SET active=true,name=excluded.name,hash=excluded.hash
 WHERE NOT members.active AND members.role='member' AND excluded.role='member'
 RETURNING id`, id, c.Email, c.Name, s.Hash(c.Password, platform.RandomID()), role).Scan(&id)
		if err != nil {
			return nil, err
		}
		if route == "join" {
			if _, err = tx.ExecContext(ctx, `INSERT INTO lifeos_access(member,restricted,finance_enabled) VALUES($1,$2,$3)
			  ON CONFLICT(member) DO UPDATE SET restricted=$2,finance_enabled=$3,version=lifeos_access.version+1`, id, restricted, enabled); err != nil {
				return nil, err
			}
		}
		if c.Locale != "" || c.TimeZone != "" {
			p := profileservice.Defaults(s)
			if c.Locale != "" && c.Locale != "ar" {
				p.Locale = c.Locale
			}
			if c.TimeZone != "" {
				p.TimeZone = c.TimeZone
			}
			if err = p.Validate(); err != nil {
				return nil, err
			}
			if err = profileservice.InsertPreferences(ctx, tx, id, p); err != nil {
				return nil, err
			}
		}
	default:
		return nil, platform.Missing
	}
	if route == "login" || route == "join" {
		if err = identitymodel.VerifyFactor(s, ctx, tx, id, c.Code); err != nil {
			return nil, err
		}
	}
	if route == "login" {
		if err = identitymodel.ClearPasswordAttempts(ctx, tx, c.Email); err != nil {
			return nil, err
		}
	}
	token := platform.RandomID()
	if _, err = tx.ExecContext(ctx, "INSERT INTO sessions VALUES($1,$2,now()+interval '14 days')", platform.Digest(token), id); err != nil {
		return nil, err
	}
	if err = platform.RegisterDevice(ctx, tx, r, id, platform.Digest(token)); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if route == "setup" {
		select {
		case s.Initialized <- struct{}{}:
		default:
		}
	}
	if platform.NativeClient(r) {
		return map[string]any{"ok": true, "token": token}, nil
	}
	s.Cookie(w, token, 14*86400)
	return platform.Done, nil
}

func Manage(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var instance string
	if err = tx.QueryRowContext(ctx, "SELECT name FROM household FOR UPDATE").Scan(&instance); err != nil {
		return nil, err
	}
	// Account and household controls authenticate independently of any app PIN.
	me, err := platform.SessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if me.Role != "owner" && r.URL.Path != "/api/profile" {
		return nil, platform.Forbidden
	}
	if r.Pattern == "POST /api/members/{id}/reset" {
		return ownerReset(s, tx, r, me)
	}
	if r.Method == "DELETE" {
		var result sql.Result
		action := "invitation-revoked"
		if strings.HasPrefix(r.URL.Path, "/api/members/") {
			action = "member-removed"
			id := r.PathValue("id")
			if _, err = tx.ExecContext(ctx, "DELETE FROM links WHERE email=(SELECT email FROM members WHERE id=$1 AND role='member')", id); err != nil {
				return nil, err
			}
			result, err = tx.ExecContext(ctx, "UPDATE members SET active=false WHERE id=$1 AND active AND role='member'", id)
			if err != nil {
				return nil, err
			}
			// The household lock also serializes the schedule worker. Keep
			// already posted entries, but require an explicit resume even if
			// the former member is invited back under the same identity.
			if count, _ := result.RowsAffected(); count > 0 {
				if _, err = tx.ExecContext(ctx, routing.PauseSchedules+" AND owner=$1", id); err != nil {
					return nil, err
				}
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE member=$1", id); err != nil {
				return nil, err
			}
		} else {
			result, err = tx.ExecContext(ctx, "DELETE FROM links WHERE id=$1 AND kind='invite'", r.PathValue("id"))
		}
		if err != nil {
			return nil, err
		}
		if n, _ := result.RowsAffected(); n == 0 {
			return nil, platform.Missing
		}
		if err = householdpkg.HouseholdEvent(ctx, tx, me.ID, action, r.PathValue("id")); err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	}
	var c platform.Credentials
	if err = platform.Decode(r, &c); err != nil {
		return nil, err
	}
	if r.URL.Path == "/api/profile" {
		if !platform.CleanName(c.Name) {
			return nil, platform.Bad("Enter your name")
		}
		if c.Household != "" && c.Household != instance {
			if me.Role != "owner" {
				return nil, platform.Forbidden
			}
			if !platform.CleanName(c.Household) {
				return nil, platform.Bad("Enter a household name")
			}
			if _, err = tx.ExecContext(ctx, "UPDATE household SET name=$1", strings.TrimSpace(c.Household)); err != nil {
				return nil, err
			}
		}
		if c.Password != "" {
			if err = s.Limit(ctx, "change-password:"+me.ID, 6); err != nil {
				return nil, err
			}
			if !platform.PasswordValid(c.Password) {
				return nil, platform.Bad("Use at least 12 characters and at most 256 bytes")
			}
			var hash string
			if err = tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", me.ID).Scan(&hash); err != nil {
				return nil, err
			}
			if !s.Matches(c.CurrentPassword, hash) {
				return nil, platform.Bad("Check the current password")
			}
			if _, err = tx.ExecContext(ctx, "UPDATE members SET hash=$1 WHERE id=$2", s.Hash(c.Password, platform.RandomID()), me.ID); err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE member=$1 AND digest<>$2", me.ID, platform.SessionDigest(r)); err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM links WHERE email=$1 AND kind='reset'", me.Email); err != nil {
				return nil, err
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE members SET name=$1 WHERE id=$2", strings.TrimSpace(c.Name), me.ID); err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	}
	email := strings.ToLower(strings.TrimSpace(c.Email))
	if !platform.CleanEmail(email) {
		return nil, platform.Bad("Enter a valid email address")
	}
	var exists, returning bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM members WHERE email=$1 AND active),EXISTS(SELECT FROM members WHERE email=$1 AND NOT active)", email).Scan(&exists, &returning); err != nil {
		return nil, err
	}
	if exists {
		return nil, platform.Problem{Code: 409, Text: "That email already belongs to a member"}
	}
	if c.Role != "" && c.Role != "member" && c.Role != "restricted" {
		return nil, platform.Bad("Choose an adult or restricted member")
	}
	token, linkID := platform.RandomID(), platform.RandomID()
	_, err = tx.ExecContext(ctx, `INSERT INTO links VALUES($1,$2,'invite',$3,now()+interval '7 days')
 ON CONFLICT(email,kind) DO UPDATE SET id=excluded.id,digest=excluded.digest,expires=excluded.expires`, linkID, platform.Digest(token), email)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO lifeos_invite(link,restricted,finance_enabled,delivery) VALUES($1,$2,coalesce($3::bool,true),'pending')
	 ON CONFLICT(link) DO UPDATE SET restricted=CASE WHEN $4::text='' THEN lifeos_invite.restricted ELSE excluded.restricted END,
	 finance_enabled=coalesce($3,lifeos_invite.finance_enabled),delivery='pending'`, linkID, c.Role == "restricted", c.FinanceEnabled, c.Role); err != nil {
		return nil, err
	}
	if err = householdpkg.HouseholdEvent(ctx, tx, me.ID, "invited", linkID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	link := s.Origin + "/#join=" + token
	sent := s.Send(email, "Join your LifeOS household", link)
	delivery := "not-configured"
	if sent {
		delivery = "sent"
	} else if platform.MailReady() || s.Deliver != nil {
		delivery = "failed"
	}
	if _, err = s.Db.ExecContext(ctx, "UPDATE lifeos_invite SET delivery=$1 WHERE link=$2", delivery, linkID); err != nil {
		return nil, err
	}
	if !returning && delivery == "failed" && platform.MailReady() {
		if err = profilemodel.QueueInviteRetry(s, ctx, linkID, token); err != nil {
			return nil, err
		}
	}
	// A copyable reactivation link would let the inviter read the former
	// member's private ledger. Require delivery to the original address.
	if returning {
		link = ""
		if !sent {
			s.Db.ExecContext(ctx, "DELETE FROM links WHERE digest=$1", platform.Digest(token))
			return nil, platform.Problem{Code: 502, Text: "Restoring a member requires delivery to their original email"}
		}
	}
	return map[string]any{"ok": true, "link": link, "sent": sent}, nil
}

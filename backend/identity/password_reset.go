package identity

import (
	"database/sql"
	householdpkg "lifeos/backend/household"
	identitymodel "lifeos/backend/identity/model"
	"lifeos/backend/internal/platform"
	"net/http"
)

func ownerReset(s *platform.Server, tx *sql.Tx, r *http.Request, me platform.Member) (any, error) {
	ctx := r.Context()
	if me.Role != "owner" {
		return nil, platform.Forbidden
	}
	var c platform.Credentials
	if err := platform.Decode(r, &c); err != nil {
		return nil, err
	}
	target := r.PathValue("id")
	var email string
	if err := tx.QueryRowContext(ctx, "SELECT email FROM members WHERE id=$1 AND role='member' AND active FOR UPDATE", target).Scan(&email); err != nil {
		return nil, err
	}
	if !platform.PasswordValid(c.Password) || c.Password != c.Confirmation {
		return nil, platform.Bad("Enter and confirm a new password of at least 12 characters and at most 256 bytes")
	}
	if err := s.Limit(ctx, "owner-reset:"+me.ID, 6); err != nil {
		return nil, err
	}
	var hash string
	if err := tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", me.ID).Scan(&hash); err != nil {
		return nil, err
	}
	if !platform.PasswordValid(c.CurrentPassword) || !s.Matches(c.CurrentPassword, hash) {
		return nil, platform.Bad("Check your current password")
	}
	if err := identitymodel.VerifyFactor(s, ctx, tx, me.ID, c.Code); err != nil {
		return nil, err
	}
	if c.CurrentPassword == c.Password {
		return nil, platform.Bad("Choose a different password for this member")
	}
	if err := identitymodel.ReplacePassword(s, ctx, tx, target, email, c.Password); err != nil {
		return nil, err
	}
	if err := householdpkg.HouseholdEvent(ctx, tx, me.ID, "member-password-reset", target); err != nil {
		return nil, err
	}
	return platform.Done, tx.Commit()
}

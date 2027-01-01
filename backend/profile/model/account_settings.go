package model

import (
	"lifeos/backend/internal/platform"
	"net/http"
	"slices"
)

// Only the signed-in member's optional locks belong in account settings.
// PIN writes still go through each app's normal reauthentication and grant
// revocation. Never query private Cinema storage or return PIN verifiers.
func AccountSettings(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	me, err := platform.SessionMember(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	var name string
	var totp bool
	if err = tx.QueryRowContext(ctx, `SELECT name, EXISTS(SELECT FROM lifeos_authenticator WHERE member=$1 AND active),
 coalesce((SELECT version FROM lifeos_avatar WHERE member=$1 AND data IS NOT NULL),0) FROM household`, me.ID).Scan(&name, &totp, &me.AvatarVersion); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT target.app, k.member IS NOT NULL
FROM unnest($4::text[]) AS target(app)
LEFT JOIN lifeos_app_lock k ON k.member=$1 AND k.app=target.app
LEFT JOIN lifeos_access l ON l.member=$1
LEFT JOIN lifeos_app_policy p ON p.member=$1 AND p.app=CASE WHEN target.app='mind-journal' THEN 'mind' ELSE target.app END
LEFT JOIN cinema_access c ON c.member=$1
WHERE target.app<>'settings' AND ($2 OR CASE target.app
WHEN 'finance' THEN coalesce(l.finance_enabled,true)
WHEN 'cinema' THEN coalesce(c.enabled,true)
ELSE coalesce(p.enabled,NOT coalesce(l.restricted,false)) END)
AND (target.app<>'mind-journal' OR NOT EXISTS (SELECT FROM lifeos_app_lock WHERE member=$1 AND app='mind')
OR EXISTS(SELECT FROM lifeos_app_grant WHERE session_key=$3 AND member=$1 AND app='mind' AND expires>clock_timestamp()))
ORDER BY target.app`, me.ID, me.Role == "owner", platform.SessionDigest(r), append(slices.Clone(LauncherApps), platform.MindJournal))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	pins, targets := []string{}, []string{}
	for rows.Next() {
		var app string
		var enabled bool
		if err = rows.Scan(&app, &enabled); err != nil {
			return nil, err
		}
		targets = append(targets, app)
		if enabled {
			pins = append(pins, app)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return platform.Fields{"me": me, "household": name, "pins": pins, "pinTargets": targets, "totpEnabled": totp}, tx.Commit()
}

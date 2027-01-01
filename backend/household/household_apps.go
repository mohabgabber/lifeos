package household

import (
	"context"
	"database/sql"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
)

// Show only policies, never usage or content. Finance has its own reauthenticated
// role editor. Journal inherits Mind. Saves still use the respective app's policy
// handler, including current lock checks, grant revocation, revision and audit.
func HouseholdApps(ctx context.Context, tx *sql.Tx, owner, session, target string) (any, error) {
	if target == owner {
		return nil, platform.Forbidden
	}
	var apps []string
	for _, app := range profilemodel.LauncherApps {
		if app != "finance" && app != "settings" {
			apps = append(apps, app)
		}
	}
	rows, err := tx.QueryContext(ctx, `
 SELECT a.app, k.app IS NOT NULL AND g.session_key IS NULL,
 CASE WHEN a.app='cinema' THEN coalesce(c.enabled,true) ELSE coalesce(p.enabled,NOT coalesce(l.restricted,false)) END,
 CASE WHEN a.app='cinema' THEN CASE WHEN c.unlimited THEN 0 ELSE coalesce(c.quota_mb,0) END ELSE coalesce(p.quota_mb,2048) END,
 CASE WHEN a.app='cinema' THEN coalesce(c.version,0) ELSE coalesce(p.revision,0) END,
 coalesce(c.max_age,CASE WHEN l.restricted THEN 12 ELSE 18 END)
 FROM members m CROSS JOIN unnest($1::text[]) WITH ORDINALITY AS a(app,position)
 LEFT JOIN lifeos_access l ON l.member=m.id
 LEFT JOIN lifeos_app_policy p ON p.member=m.id AND p.app=a.app
 LEFT JOIN cinema_access c ON c.member=m.id AND a.app='cinema'
 LEFT JOIN lifeos_app_lock k ON k.member=$2 AND k.app=a.app
 LEFT JOIN lifeos_app_grant g ON g.member=k.member AND g.app=k.app AND g.session_key=$3 AND g.expires>clock_timestamp()
 WHERE m.id=$4 AND m.active AND m.role='member' ORDER BY a.position`, apps, owner, session, target)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	policies := []platform.Fields{}
	for rows.Next() {
		var app string
		var locked, enabled bool
		var quota, version, age int
		if err = rows.Scan(&app, &locked, &enabled, &quota, &version, &age); err != nil {
			return nil, err
		}
		item := platform.Fields{"app": app, "locked": locked}
		if !locked {
			item["enabled"], item["quotaMB"], item["version"] = enabled, platform.EffectiveAppQuota(app, quota), version
			if app == "cinema" {
				item["age"] = age
			}
		}
		policies = append(policies, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(policies) == 0 {
		return nil, platform.Missing
	}
	return platform.Fields{"member": target, "apps": policies}, nil
}

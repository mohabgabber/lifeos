package household

import (
	"context"
	"database/sql"
	financemodel "lifeos/backend/finance/model"
	financeservice "lifeos/backend/finance/service"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	syncdatamodel "lifeos/backend/syncdata/model"
)

const HouseholdSchema = profilemodel.CenterSchema + syncdatamodel.RecoverySchema + syncdatamodel.HandoffSchema + `
CREATE TABLE IF NOT EXISTS lifeos_preferences(member text PRIMARY KEY REFERENCES members(id),body jsonb NOT NULL);
CREATE TABLE IF NOT EXISTS lifeos_access(
 member text PRIMARY KEY REFERENCES members(id),restricted boolean NOT NULL DEFAULT false,
 finance_enabled boolean NOT NULL DEFAULT true,quota_mb int NOT NULL DEFAULT 0 CHECK(quota_mb BETWEEN 0 AND 1048576),
 version int NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS lifeos_invite(
 link text PRIMARY KEY REFERENCES links(id) ON DELETE CASCADE ON UPDATE CASCADE,
 restricted boolean NOT NULL, finance_enabled boolean NOT NULL,delivery text NOT NULL
);
CREATE TABLE IF NOT EXISTS lifeos_household_event(
 seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,at_time timestamptz NOT NULL DEFAULT clock_timestamp(),
 actor text NOT NULL REFERENCES members(id),action text NOT NULL,target text NOT NULL
);
CREATE OR REPLACE TRIGGER household_events_guard BEFORE UPDATE OR DELETE ON lifeos_household_event
 FOR EACH ROW EXECUTE FUNCTION reject_history_edits();
CREATE OR REPLACE FUNCTION private_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF current_setting('lifeos.restricted',true)='yes' AND NEW.body->>'visibility' IN ('member','household') AND
   EXISTS(SELECT FROM lifeos_access WHERE member=NEW.owner AND restricted) AND
   (TG_OP='INSERT' OR NEW.body IS DISTINCT FROM OLD.body) THEN
   RAISE EXCEPTION 'Restricted accounts may only add or change private entries' USING ERRCODE='PLA01';
 END IF;
 RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER private_only_guard BEFORE INSERT OR UPDATE ON entries FOR EACH ROW EXECUTE FUNCTION private_only();
`

func HouseholdEvent(ctx context.Context, tx *sql.Tx, actor, action, target string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO lifeos_household_event(actor,action,target) VALUES($1,$2,$3)`, actor, action, platform.Digest("household:" + target)[:12])
	return err
}

func MemberStorage(ctx context.Context, tx *sql.Tx, id string) (int64, int, error) {
	var bytes int64
	var quota int
	err := tx.QueryRowContext(ctx, `SELECT coalesce((SELECT sum(octet_length(data)) FROM uploads WHERE owner=$1),0)
 +coalesce((SELECT sum(octet_length(v.data)) FROM upload_versions v JOIN uploads u ON u.id=v.document_id WHERE u.owner=$1),0),
 coalesce((SELECT quota_mb FROM lifeos_access WHERE member=$1),0)`, id).Scan(&bytes, &quota)
	return bytes, quota, err
}

func HouseholdDirectory(ctx context.Context, tx *sql.Tx, me platform.Member) (any, error) {
	var name string
	if err := tx.QueryRowContext(ctx, "SELECT name FROM household").Scan(&name); err != nil {
		return nil, err
	}
	st := financeservice.State{Me: me, Members: []platform.Member{}, Invites: []financemodel.Invitation{}}
	if err := st.LoadMembers(ctx, tx); err != nil {
		return nil, err
	}
	if err := st.LoadInvites(ctx, tx); err != nil {
		return nil, err
	}
	return platform.Fields{"household": name, "me": me, "members": st.Members, "invites": st.Invites, "smtp": platform.MailReady()}, nil
}

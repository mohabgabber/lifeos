package model

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/platform"
	"log"
	"time"
)

type ProfileMail struct{ To, Subject, Body string }

func profileMailCipher() (cipher.AEAD, error) {
	key, err := platform.SecurityKey("mail/outbox")
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func mailBinding(id, kind, hash string) []byte {
	return []byte("lifeos/mail/v1\x00" + id + "\x00" + kind + "\x00" + hash)
}

func enqueueProfileMail(ctx context.Context, tx *sql.Tx, kind, hash string, expires time.Time, message ProfileMail) error {
	aead, err := profileMailCipher()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(message)
	if err != nil {
		return err
	}
	id := platform.RandomID()
	encrypted := aead.Seal(nil, nil, raw, mailBinding(id, kind, hash))
	_, err = tx.ExecContext(ctx, `INSERT INTO lifeos_mail_outbox(id,kind,link_hash,encrypted,expires)
		VALUES($1,$2,$3,$4,$5) ON CONFLICT(kind,link_hash) DO NOTHING`, id, kind, hash, encrypted, expires)
	return err
}

// Only newly invited addresses are eligible. A former member's restoration
// always follows the existing direct-delivery path, without a copyable link.
func QueueInviteRetry(s *platform.Server, ctx context.Context, linkID, token string) error {
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT singleton FROM household FOR SHARE`); err != nil {
		return err
	}
	hash := platform.Digest(token)
	var expires time.Time
	var email string
	err = tx.QueryRowContext(ctx, `SELECT l.email,l.expires FROM links l JOIN lifeos_invite i ON i.link=l.id
		WHERE l.kind='invite' AND l.id=$1 AND l.digest=$2 AND l.expires>clock_timestamp()
		AND i.delivery IN ('failed','queued') AND NOT EXISTS(SELECT FROM members WHERE email=l.email)
		FOR UPDATE OF l,i`, linkID, hash).Scan(&email, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = enqueueProfileMail(ctx, tx, "invite", hash, expires, ProfileMail{email, "Join your LifeOS household", s.Origin + "/#join=" + token}); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE lifeos_invite SET delivery='queued' WHERE link=$1", linkID); err != nil {
		return err
	}
	return tx.Commit()
}

type profileDelivery struct {
	Id, kind, Hash, lease string `json:"-"`
	encrypted             []byte
	attempts              int
}

func ReserveProfileMail(s *platform.Server, ctx context.Context) (profileDelivery, error) {
	var item profileDelivery
	if _, err := s.Db.ExecContext(ctx, "DELETE FROM lifeos_email_change WHERE expires<=clock_timestamp()"); err != nil {
		return item, err
	}
	if _, err := s.Db.ExecContext(ctx, "DELETE FROM lifeos_mail_outbox WHERE expires<=clock_timestamp()"); err != nil {
		return item, err
	}
	if s.Deliver == nil && !platform.MailReady() {
		return item, nil
	}
	item.lease = platform.RandomID()
	err := s.Db.QueryRowContext(ctx, `WITH pending AS (
		SELECT id FROM lifeos_mail_outbox o WHERE o.expires>clock_timestamp() AND o.next_attempt<=now()
		AND (o.lease_until IS NULL OR o.lease_until<=now())
		AND (o.kind='notice' OR (o.kind='verify' AND EXISTS(
			SELECT FROM lifeos_email_change c JOIN members m ON m.id=c.member AND m.active AND m.email=c.prior_email
			WHERE c.token_hash=o.link_hash AND c.expires>clock_timestamp()))
		OR (o.kind='invite' AND EXISTS(
			SELECT FROM links l JOIN lifeos_invite i ON i.link=l.id WHERE l.kind='invite' AND i.delivery='queued'
			AND l.digest=o.link_hash AND l.expires>clock_timestamp()
			AND NOT EXISTS(SELECT FROM members WHERE email=l.email))))
		ORDER BY o.next_attempt,o.id LIMIT 1 FOR UPDATE OF o SKIP LOCKED
	) UPDATE lifeos_mail_outbox m SET lease=$1,lease_until=clock_timestamp()+interval '1 minute',attempts=attempts+1
		FROM pending WHERE m.id=pending.id RETURNING m.id,m.kind,m.link_hash,m.encrypted,m.attempts`, item.lease).
		Scan(&item.Id, &item.kind, &item.Hash, &item.encrypted, &item.attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return profileDelivery{}, nil
	}
	return item, err
}

func finishProfileMail(s *platform.Server, ctx context.Context, item profileDelivery, sent bool) error {
	if !sent && item.attempts < 10 {
		delay := min(1800, 30<<(item.attempts-1))
		_, err := s.Db.ExecContext(ctx, `UPDATE lifeos_mail_outbox
			SET lease=NULL,lease_until=NULL,next_attempt=clock_timestamp()+$3::int*interval '1 second'
			WHERE id=$1 AND lease=$2`, item.Id, item.lease, delay)
		return err
	}
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT singleton FROM household FOR UPDATE`); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM lifeos_mail_outbox WHERE id=$1 AND lease=$2", item.Id, item.lease)
	if err != nil {
		return err
	}
	if removed, _ := result.RowsAffected(); removed == 0 {
		return nil
	}
	status := "failed"
	if sent {
		status = "sent"
	}
	switch item.kind {
	case "verify":
		_, err = tx.ExecContext(ctx, `UPDATE lifeos_email_change SET delivery=$1 WHERE token_hash=$2`, status, item.Hash)
	case "invite":
		_, err = tx.ExecContext(ctx, `UPDATE lifeos_invite i SET delivery=$1 FROM links l
			WHERE i.link=l.id AND l.kind='invite' AND l.digest=$2`, status, item.Hash)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func DeliverProfileMail(s *platform.Server, ctx context.Context) error {
	item, err := ReserveProfileMail(s, ctx)
	if err != nil || item.Id == "" {
		return err
	}
	aead, err := profileMailCipher()
	if err != nil {
		return finishProfileMail(s, ctx, item, false)
	}
	raw, err := aead.Open(nil, nil, item.encrypted, mailBinding(item.Id, item.kind, item.Hash))
	var message ProfileMail
	if err != nil || json.Unmarshal(raw, &message) != nil || !platform.CleanEmail(message.To) {
		return finishProfileMail(s, ctx, item, false)
	}
	// Superseding a link removes the ciphertext immediately. Recheck the
	// claim before SMTP without holding a transaction over the network.
	var ready bool
	if err = s.Db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM lifeos_mail_outbox WHERE id=$1 AND lease=$2
		AND lease_until>clock_timestamp() AND expires>clock_timestamp())`, item.Id, item.lease).Scan(&ready); err != nil || !ready {
		return err
	}
	sent := s.Send(message.To, message.Subject, message.Body)
	return finishProfileMail(s, ctx, item, sent)
}

func MailWorker(s *platform.Server, ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := DeliverProfileMail(s, ctx); err != nil && ctx.Err() == nil {
			log.Printf("mail queue unavailable: %T", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

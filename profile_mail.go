package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"time"
)

type profileMail struct{ To, Subject, Body string }

func profileMailCipher() (cipher.AEAD, error) {
	key, err := securityKey("mail/outbox")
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

func enqueueProfileMail(ctx context.Context, tx *sql.Tx, kind, hash string, expires time.Time, message profileMail) error {
	aead, err := profileMailCipher()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(message)
	if err != nil {
		return err
	}
	id := randomID()
	encrypted := aead.Seal(nil, nil, raw, mailBinding(id, kind, hash))
	_, err = tx.ExecContext(ctx, `INSERT INTO lifeos_mail_outbox(id,kind,link_hash,encrypted,expires)
		VALUES($1,$2,$3,$4,$5) ON CONFLICT(kind,link_hash) DO NOTHING`, id, kind, hash, encrypted, expires)
	return err
}

// Only newly invited addresses are eligible. A former member's restoration
// always follows the existing direct-delivery path, without a copyable link.
func (s *server) queueInviteRetry(ctx context.Context, linkID, token string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT singleton FROM household FOR SHARE`); err != nil {
		return err
	}
	hash := digest(token)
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
	if err = enqueueProfileMail(ctx, tx, "invite", hash, expires, profileMail{email, "Join your LifeOS household", s.origin + "/#join=" + token}); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE lifeos_invite SET delivery='queued' WHERE link=$1", linkID); err != nil {
		return err
	}
	return tx.Commit()
}

type profileDelivery struct {
	id, kind, hash, lease string
	encrypted             []byte
	attempts              int
}

func (s *server) reserveProfileMail(ctx context.Context) (profileDelivery, error) {
	var item profileDelivery
	if _, err := s.db.ExecContext(ctx, "DELETE FROM lifeos_email_change WHERE expires<=clock_timestamp()"); err != nil {
		return item, err
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM lifeos_mail_outbox WHERE expires<=clock_timestamp()"); err != nil {
		return item, err
	}
	if s.deliver == nil && !mailReady() {
		return item, nil
	}
	item.lease = randomID()
	err := s.db.QueryRowContext(ctx, `WITH pending AS (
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
		Scan(&item.id, &item.kind, &item.hash, &item.encrypted, &item.attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return profileDelivery{}, nil
	}
	return item, err
}

func (s *server) finishProfileMail(ctx context.Context, item profileDelivery, sent bool) error {
	if !sent && item.attempts < 10 {
		delay := min(1800, 30<<(item.attempts-1))
		_, err := s.db.ExecContext(ctx, `UPDATE lifeos_mail_outbox
			SET lease=NULL,lease_until=NULL,next_attempt=clock_timestamp()+$3::int*interval '1 second'
			WHERE id=$1 AND lease=$2`, item.id, item.lease, delay)
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT singleton FROM household FOR UPDATE`); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM lifeos_mail_outbox WHERE id=$1 AND lease=$2", item.id, item.lease)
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
		_, err = tx.ExecContext(ctx, `UPDATE lifeos_email_change SET delivery=$1 WHERE token_hash=$2`, status, item.hash)
	case "invite":
		_, err = tx.ExecContext(ctx, `UPDATE lifeos_invite i SET delivery=$1 FROM links l
			WHERE i.link=l.id AND l.kind='invite' AND l.digest=$2`, status, item.hash)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *server) deliverProfileMail(ctx context.Context) error {
	item, err := s.reserveProfileMail(ctx)
	if err != nil || item.id == "" {
		return err
	}
	aead, err := profileMailCipher()
	if err != nil {
		return s.finishProfileMail(ctx, item, false)
	}
	raw, err := aead.Open(nil, nil, item.encrypted, mailBinding(item.id, item.kind, item.hash))
	var message profileMail
	if err != nil || json.Unmarshal(raw, &message) != nil || !cleanEmail(message.To) {
		return s.finishProfileMail(ctx, item, false)
	}
	// Superseding a link removes the ciphertext immediately. Recheck the
	// claim before SMTP without holding a transaction over the network.
	var ready bool
	if err = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM lifeos_mail_outbox WHERE id=$1 AND lease=$2
		AND lease_until>clock_timestamp() AND expires>clock_timestamp())`, item.id, item.lease).Scan(&ready); err != nil || !ready {
		return err
	}
	sent := s.send(message.To, message.Subject, message.Body)
	return s.finishProfileMail(ctx, item, sent)
}

func (s *server) mailWorker(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := s.deliverProfileMail(ctx); err != nil && ctx.Err() == nil {
			log.Printf("mail queue unavailable: %T", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/term"
)

func (s *server) ownerReset(tx *sql.Tx, r *http.Request, me member) (any, error) {
	ctx := r.Context()
	if me.Role != "owner" {
		return nil, forbidden
	}
	var c credentials
	if err := decode(r, &c); err != nil {
		return nil, err
	}
	target := r.PathValue("id")
	var email string
	if err := tx.QueryRowContext(ctx, "SELECT email FROM members WHERE id=$1 AND role='member' AND active FOR UPDATE", target).Scan(&email); err != nil {
		return nil, err
	}
	if !passwordValid(c.Password) || c.Password != c.Confirmation {
		return nil, bad("Enter and confirm a new password of at least 12 characters and at most 256 bytes")
	}
	if err := s.limit(ctx, "owner-reset:"+me.ID, 6); err != nil {
		return nil, err
	}
	var hash string
	if err := tx.QueryRowContext(ctx, "SELECT hash FROM members WHERE id=$1", me.ID).Scan(&hash); err != nil {
		return nil, err
	}
	if !passwordValid(c.CurrentPassword) || !s.matches(c.CurrentPassword, hash) {
		return nil, bad("Check your current password")
	}
	if err := s.verifyFactor(ctx, tx, me.ID, c.Code); err != nil {
		return nil, err
	}
	if c.CurrentPassword == c.Password {
		return nil, bad("Choose a different password for this member")
	}
	if err := s.replacePassword(ctx, tx, target, email, c.Password); err != nil {
		return nil, err
	}
	if err := householdEvent(ctx, tx, me.ID, "member-password-reset", target); err != nil {
		return nil, err
	}
	return done, tx.Commit()
}

// The caller locks the household, then the active target member. Neither
// administrative path disables a second factor or issues a new session.
func (s *server) replacePassword(ctx context.Context, tx *sql.Tx, id, email, password string) error {
	if !passwordValid(password) {
		return bad("Use at least 12 characters and at most 256 bytes")
	}
	if _, err := tx.ExecContext(ctx, "UPDATE members SET hash=$1 WHERE id=$2", s.hash(password, randomID()), id); err != nil {
		return err
	}
	for _, stmt := range []string{
		"DELETE FROM sessions WHERE member=$1",
		"DELETE FROM lifeos_email_change WHERE member=$1",
		"DELETE FROM lifeos_passkey_challenge WHERE member=$1",
	} {
		if _, err := tx.ExecContext(ctx, stmt, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM links WHERE email=$1", email); err != nil {
		return err
	}
	return clearPasswordAttempts(ctx, tx, email)
}

func resetCommand(db *sql.DB, args []string) error {
	if len(args) != 2 || args[0] != "reset-password" {
		return errors.New("usage: /app/ledger reset-password <email>")
	}
	email := strings.ToLower(strings.TrimSpace(args[1]))
	if !cleanEmail(email) {
		return errors.New("enter a valid email")
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("open an interactive terminal with docker exec -it")
	}
	read := func(label string) (string, error) {
		fmt.Fprint(os.Stderr, label)
		secret, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		defer clear(secret)
		return string(secret), err
	}
	password, err := read("New password: ")
	if err != nil || !passwordValid(password) {
		return errors.New("use at least 12 characters and at most 256 bytes")
	}
	confirm, err := read("Confirm password: ")
	if err != nil || password != confirm {
		return errors.New("passwords do not match")
	}
	s := server{db: db, passwordSlots: make(chan struct{}, 1)}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err = s.containerReset(ctx, email, password); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("no active member found")
		}
		return errors.New("could not reset password")
	}
	fmt.Println("Password updated. All sessions for this account have ended.")
	return nil
}

func (s *server) containerReset(ctx context.Context, email, password string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT singleton FROM household FOR UPDATE"); err != nil {
		return err
	}
	var id string
	if err = tx.QueryRowContext(ctx, "SELECT id FROM members WHERE email=$1 AND active FOR UPDATE", email).Scan(&id); err != nil {
		return err
	}
	if err = s.replacePassword(ctx, tx, id, email, password); err != nil {
		return err
	}
	if err = securityAudit(ctx, tx, id, "container-password-reset", ""); err != nil {
		return err
	}
	return tx.Commit()
}

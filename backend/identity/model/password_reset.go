package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"golang.org/x/term"
	"lifeos/backend/internal/platform"
	"os"
	"strings"
	"time"
)

// The caller locks the household, then the active target member. Neither
// administrative path disables a second factor or issues a new session.
func ReplacePassword(s *platform.Server, ctx context.Context, tx *sql.Tx, id, email, password string) error {
	if !platform.PasswordValid(password) {
		return platform.Bad("Use at least 12 characters and at most 256 bytes")
	}
	if _, err := tx.ExecContext(ctx, "UPDATE members SET hash=$1 WHERE id=$2", s.Hash(password, platform.RandomID()), id); err != nil {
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
	return ClearPasswordAttempts(ctx, tx, email)
}

func ResetCommand(db *sql.DB, args []string) error {
	if len(args) != 2 || args[0] != "reset-password" {
		return errors.New("usage: /app/ledger reset-password <email>")
	}
	email := strings.ToLower(strings.TrimSpace(args[1]))
	if !platform.CleanEmail(email) {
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
	if err != nil || !platform.PasswordValid(password) {
		return errors.New("use at least 12 characters and at most 256 bytes")
	}
	confirm, err := read("Confirm password: ")
	if err != nil || password != confirm {
		return errors.New("passwords do not match")
	}
	s := platform.Server{Db: db, PasswordSlots: make(chan struct{}, 1)}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err = ContainerReset(&s, ctx, email, password); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("no active member found")
		}
		return errors.New("could not reset password")
	}
	fmt.Println("Password updated. All sessions for this account have ended.")
	return nil
}

func ContainerReset(s *platform.Server, ctx context.Context, email, password string) error {
	tx, err := s.Db.BeginTx(ctx, nil)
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
	if err = ReplacePassword(s, ctx, tx, id, email, password); err != nil {
		return err
	}
	if err = platform.SecurityAudit(ctx, tx, id, "container-password-reset", ""); err != nil {
		return err
	}
	return tx.Commit()
}

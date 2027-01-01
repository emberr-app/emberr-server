package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotInvited = errors.New("email has no invite")

// WaitlistTable holds the people who asked to join the beta and the invites that were not used yet.
type WaitlistTable struct {
	pool *pgxpool.Pool
}

// ProtectedEmail is an email as it is stored: a keyed hash to find it and a locked copy to read it back.
type ProtectedEmail struct {
	Hash       string
	Ciphertext []byte
	Nonce      []byte
}

// WaitlistEntry is one person who waits for an invite.
type WaitlistEntry struct {
	Email     ProtectedEmail
	Devices   []string
	CreatedAt int64
}

const withoutAccount = `NOT EXISTS (SELECT 1 FROM accounts WHERE accounts.email_hash = beta_waitlist.email_hash)`

// NewWaitlistTable returns the waiting list in this database.
func NewWaitlistTable(pool *pgxpool.Pool) WaitlistTable {
	return WaitlistTable{pool: pool}
}

// AddIfNew saves the person unless the email is already on the list or has an account.
func (table WaitlistTable) AddIfNew(ctx context.Context, email ProtectedEmail, devices []string) error {
	_, err := table.pool.Exec(ctx,
		`INSERT INTO beta_waitlist (email_hash, encrypted_email, encrypted_email_nonce, devices)
		SELECT $1::text, $2::bytea, $3::bytea, $4::text[]
		WHERE NOT EXISTS (SELECT 1 FROM accounts WHERE email_hash = $1::text)
		ON CONFLICT (email_hash) DO NOTHING`,
		email.Hash, email.Ciphertext, email.Nonce, devices,
	)
	if err != nil {
		return fmt.Errorf("add to waiting list: %w", err)
	}
	return nil
}

// IsInvited reports whether the email has an invite that was not used yet.
func (table WaitlistTable) IsInvited(ctx context.Context, emailHash string) (bool, error) {
	var invited bool
	err := table.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM beta_waitlist WHERE email_hash = $1 AND invited_at IS NOT NULL)`,
		emailHash,
	).Scan(&invited)
	if err != nil {
		return false, fmt.Errorf("check invite: %w", err)
	}
	return invited, nil
}

// ListWaiting returns everyone without an invite or an account, longest waiting first.
func (table WaitlistTable) ListWaiting(ctx context.Context) ([]WaitlistEntry, error) {
	rows, err := table.pool.Query(ctx,
		`SELECT email_hash, encrypted_email, encrypted_email_nonce, devices, created_at
		FROM beta_waitlist
		WHERE invited_at IS NULL AND `+withoutAccount+`
		ORDER BY created_at, email_hash`,
	)
	if err != nil {
		return nil, fmt.Errorf("list waiting people: %w", err)
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (WaitlistEntry, error) {
		var entry WaitlistEntry
		err := row.Scan(&entry.Email.Hash, &entry.Email.Ciphertext, &entry.Email.Nonce, &entry.Devices, &entry.CreatedAt)
		return entry, err
	})
	if err != nil {
		return nil, fmt.Errorf("read waiting people: %w", err)
	}
	return entries, nil
}

// CountUnusedInvites returns how many invited people have no account yet.
func (table WaitlistTable) CountUnusedInvites(ctx context.Context) (int, error) {
	var count int
	err := table.pool.QueryRow(ctx,
		`SELECT count(*) FROM beta_waitlist WHERE invited_at IS NOT NULL AND `+withoutAccount,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count unused invites: %w", err)
	}
	return count, nil
}

// MarkInvited invites the email, adding it without devices when it is not on the list and keeping the time of an earlier invite.
func (table WaitlistTable) MarkInvited(ctx context.Context, email ProtectedEmail) error {
	_, err := table.pool.Exec(ctx,
		`INSERT INTO beta_waitlist (email_hash, encrypted_email, encrypted_email_nonce, devices, invited_at)
		VALUES ($1, $2, $3, '{}', now_utc_micro_seconds())
		ON CONFLICT (email_hash) DO UPDATE SET invited_at = coalesce(beta_waitlist.invited_at, EXCLUDED.invited_at)`,
		email.Hash, email.Ciphertext, email.Nonce,
	)
	if err != nil {
		return fmt.Errorf("mark as invited: %w", err)
	}
	return nil
}

func useUpInvite(ctx context.Context, tx pgx.Tx, emailHash string) error {
	result, err := tx.Exec(ctx, `DELETE FROM beta_waitlist WHERE email_hash = $1 AND invited_at IS NOT NULL`, emailHash)
	if err != nil {
		return fmt.Errorf("use up invite: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotInvited
	}
	return nil
}

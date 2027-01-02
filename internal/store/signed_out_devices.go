package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// SignedOutDeviceTable remembers the sessions that were ended on purpose, also after their account is deleted.
type SignedOutDeviceTable struct {
	pool *pgxpool.Pool
}

// NewSignedOutDeviceTable returns the table in the given database.
func NewSignedOutDeviceTable(pool *pgxpool.Pool) SignedOutDeviceTable {
	return SignedOutDeviceTable{pool: pool}
}

// Contains reports whether the session with this token hash was ended on purpose.
func (table SignedOutDeviceTable) Contains(ctx context.Context, tokenHash []byte) (bool, error) {
	var signedOut bool
	err := table.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM signed_out_devices WHERE token_hash = $1)`, tokenHash).Scan(&signedOut)
	if err != nil {
		return false, fmt.Errorf("look for signed-out device: %w", err)
	}
	return signedOut, nil
}

// DeleteOlderThan deletes the records whose age is over the given one and returns how many it deleted.
func (table SignedOutDeviceTable) DeleteOlderThan(ctx context.Context, age time.Duration) (int64, error) {
	result, err := table.pool.Exec(ctx, `DELETE FROM signed_out_devices WHERE signed_out_at < now_utc_micro_seconds() - $1`, age.Microseconds())
	if err != nil {
		return 0, fmt.Errorf("delete old signed-out devices: %w", err)
	}
	return result.RowsAffected(), nil
}

func signOutSessions(ctx context.Context, database statementRunner, sessionCondition string, arguments ...any) (int64, error) {
	result, err := database.Exec(ctx,
		`WITH ended_sessions AS (
			DELETE FROM sessions WHERE `+sessionCondition+` RETURNING token_hash
		)
		INSERT INTO signed_out_devices (token_hash)
		SELECT token_hash FROM ended_sessions`,
		arguments...,
	)
	if err != nil {
		return 0, fmt.Errorf("sign out sessions: %w", err)
	}
	return result.RowsAffected(), nil
}

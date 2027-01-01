package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/emberr-app/emberr-server/internal/plans"
)

var (
	ErrAccountNotFound  = errors.New("no account has this email, nothing was changed")
	ErrPaidSubscription = errors.New("this account has a subscription from a payment provider, nothing was changed")
)

type SubscriptionTable struct {
	pool *pgxpool.Pool
}

type Subscription struct {
	Plan               string `json:"plan"`
	StorageLimitBytes  int64  `json:"storageLimitBytes"`
	ExpiresAt          int64  `json:"expiresAt"`
	CloudCopyRemovedAt *int64 `json:"cloudCopyRemovedAt"`
}

type UploadAllowance struct {
	Active            bool
	StorageUsedBytes  int64
	StorageLimitBytes int64
}

// EndedTrial is a trial account whose cloud copy is still there; EmailsSentAt holds only emails sent since this trial ended.
type EndedTrial struct {
	AccountID           int64
	ExpiresAt           int64
	EncryptedEmail      []byte
	EncryptedEmailNonce []byte
	EmailsSentAt        map[string]int64
}

func NewSubscriptionTable(pool *pgxpool.Pool) SubscriptionTable {
	return SubscriptionTable{pool: pool}
}

func insertTrial(ctx context.Context, tx pgx.Tx, accountID int64) error {
	_, err := tx.Exec(ctx,
		`INSERT INTO subscriptions (account_id, plan, storage_limit_bytes, expires_at) VALUES ($1, $2, $3, now_utc_micro_seconds() + $4)`,
		accountID, plans.Trial.Name, plans.Trial.StorageLimitBytes, plans.Trial.Length.Microseconds(),
	)
	if err != nil {
		return fmt.Errorf("insert trial subscription: %w", err)
	}
	return nil
}

// ChangePlan starts the plan from today for the account with this email hash, unless a payment provider manages it.
func (table SubscriptionTable) ChangePlan(ctx context.Context, emailHash string, plan plans.Plan) (Subscription, error) {
	subscription := Subscription{Plan: plan.Name, StorageLimitBytes: plan.StorageLimitBytes}
	err := pgx.BeginFunc(ctx, table.pool, func(tx pgx.Tx) error {
		accountID, err := lockSubscriptionWithoutProvider(ctx, tx, emailHash)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx,
			`UPDATE subscriptions SET plan = $2, storage_limit_bytes = $3, expires_at = now_utc_micro_seconds() + $4, cloud_copy_removed_at = NULL
			WHERE account_id = $1
			RETURNING expires_at`,
			accountID, plan.Name, plan.StorageLimitBytes, plan.Length.Microseconds(),
		).Scan(&subscription.ExpiresAt)
		if err != nil {
			return fmt.Errorf("update subscription: %w", err)
		}
		return nil
	})
	if err != nil {
		return Subscription{}, fmt.Errorf("change plan: %w", err)
	}
	return subscription, nil
}

func lockSubscriptionWithoutProvider(ctx context.Context, tx pgx.Tx, emailHash string) (int64, error) {
	var accountID int64
	var hasProvider bool
	err := tx.QueryRow(ctx,
		`SELECT subscriptions.account_id, subscriptions.provider IS NOT NULL
		FROM subscriptions JOIN accounts ON accounts.account_id = subscriptions.account_id
		WHERE accounts.email_hash = $1
		FOR UPDATE OF subscriptions`,
		emailHash,
	).Scan(&accountID, &hasProvider)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrAccountNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("lock subscription: %w", err)
	}
	if hasProvider {
		return 0, ErrPaidSubscription
	}
	return accountID, nil
}

func (table SubscriptionTable) Find(ctx context.Context, accountID int64) (Subscription, error) {
	var subscription Subscription
	err := table.pool.QueryRow(ctx,
		`SELECT plan, storage_limit_bytes, expires_at, cloud_copy_removed_at FROM subscriptions WHERE account_id = $1`,
		accountID,
	).Scan(&subscription.Plan, &subscription.StorageLimitBytes, &subscription.ExpiresAt, &subscription.CloudCopyRemovedAt)
	if err != nil {
		return Subscription{}, fmt.Errorf("load subscription: %w", err)
	}
	return subscription, nil
}

func (table SubscriptionTable) FindUploadAllowance(ctx context.Context, accountID int64) (UploadAllowance, error) {
	var allowance UploadAllowance
	err := table.pool.QueryRow(ctx,
		`SELECT now_utc_micro_seconds() < subscriptions.expires_at, accounts.storage_used_bytes, subscriptions.storage_limit_bytes
		FROM accounts JOIN subscriptions ON subscriptions.account_id = accounts.account_id
		WHERE accounts.account_id = $1`,
		accountID,
	).Scan(&allowance.Active, &allowance.StorageUsedBytes, &allowance.StorageLimitBytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return UploadAllowance{}, nil
	}
	if err != nil {
		return UploadAllowance{}, fmt.Errorf("load upload allowance: %w", err)
	}
	return allowance, nil
}

// ListEndedTrialsWithCloudCopy returns every ended trial whose cloud copy has not been removed.
func (table SubscriptionTable) ListEndedTrialsWithCloudCopy(ctx context.Context) ([]EndedTrial, error) {
	rows, err := table.pool.Query(ctx,
		`SELECT subscriptions.account_id, subscriptions.expires_at, accounts.encrypted_email, accounts.encrypted_email_nonce,
			coalesce(array_agg(subscription_emails.kind) FILTER (WHERE subscription_emails.kind IS NOT NULL), '{}'),
			coalesce(array_agg(subscription_emails.sent_at) FILTER (WHERE subscription_emails.kind IS NOT NULL), '{}')
		FROM subscriptions
		JOIN accounts ON accounts.account_id = subscriptions.account_id
		LEFT JOIN subscription_emails ON subscription_emails.account_id = subscriptions.account_id AND subscription_emails.sent_at >= subscriptions.expires_at
		WHERE subscriptions.plan = $1 AND subscriptions.cloud_copy_removed_at IS NULL AND subscriptions.expires_at <= now_utc_micro_seconds()
		GROUP BY subscriptions.account_id, subscriptions.expires_at, accounts.encrypted_email, accounts.encrypted_email_nonce
		ORDER BY subscriptions.account_id`,
		plans.Trial.Name,
	)
	if err != nil {
		return nil, fmt.Errorf("list ended trials: %w", err)
	}
	endedTrials, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (EndedTrial, error) {
		var endedTrial EndedTrial
		var sentKinds []string
		var sentTimes []int64
		if err := row.Scan(&endedTrial.AccountID, &endedTrial.ExpiresAt, &endedTrial.EncryptedEmail, &endedTrial.EncryptedEmailNonce, &sentKinds, &sentTimes); err != nil {
			return EndedTrial{}, err
		}
		endedTrial.EmailsSentAt = make(map[string]int64, len(sentKinds))
		for index, kind := range sentKinds {
			endedTrial.EmailsSentAt[kind] = sentTimes[index]
		}
		return endedTrial, nil
	})
	if err != nil {
		return nil, fmt.Errorf("read ended trials: %w", err)
	}
	return endedTrials, nil
}

// RecordEmailSent saves that the email went out just now, replacing the time of an earlier trial's email of the same kind.
func (table SubscriptionTable) RecordEmailSent(ctx context.Context, accountID int64, kind string) error {
	_, err := table.pool.Exec(ctx,
		`INSERT INTO subscription_emails (account_id, kind, sent_at) VALUES ($1, $2, now_utc_micro_seconds())
		ON CONFLICT (account_id, kind) DO UPDATE SET sent_at = EXCLUDED.sent_at`,
		accountID, kind,
	)
	if err != nil {
		return fmt.Errorf("record subscription email: %w", err)
	}
	return nil
}

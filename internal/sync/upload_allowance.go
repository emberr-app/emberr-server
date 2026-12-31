package sync

import (
	"context"
	"errors"

	"github.com/emberr-app/emberr-server/internal/store"
)

const StorageOverflowAboveLimit = 50 << 20

var (
	ErrNoActiveSubscription = errors.New("no active subscription")
	ErrStorageLimitExceeded = errors.New("storage limit exceeded")
)

func checkUploadAllowed(ctx context.Context, subscriptionTable store.SubscriptionTable, accountID int64, newBytes int64) error {
	allowance, err := findActiveUploadAllowance(ctx, subscriptionTable, accountID)
	if err != nil {
		return err
	}
	return checkFitsStorageLimit(allowance, newBytes)
}

func findActiveUploadAllowance(ctx context.Context, subscriptionTable store.SubscriptionTable, accountID int64) (store.UploadAllowance, error) {
	allowance, err := subscriptionTable.FindUploadAllowance(ctx, accountID)
	if err != nil {
		return store.UploadAllowance{}, err
	}
	if !allowance.Active {
		return store.UploadAllowance{}, ErrNoActiveSubscription
	}
	return allowance, nil
}

func checkFitsStorageLimit(allowance store.UploadAllowance, newBytes int64) error {
	if newBytes > 0 && allowance.StorageUsedBytes+newBytes > allowance.StorageLimitBytes+StorageOverflowAboveLimit {
		return ErrStorageLimitExceeded
	}
	return nil
}

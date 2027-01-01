package sync

import (
	"context"
	"errors"
	"fmt"

	"github.com/emberr-app/emberr-server/internal/store"
)

// ItemCommit is one item of a batch with the revision its device last saw.
type ItemCommit struct {
	BaseRevision int64
	Item         store.Item
}

// ItemCommitResult holds a saved item's new revision, or the reason only that item was refused.
type ItemCommitResult struct {
	Revision int64
	Refusal  error
}

// UploadRequest names an item and the size of the blob its device wants to upload.
type UploadRequest struct {
	ItemID    string
	SizeBytes int64
}

// UploadURLResult holds an item's upload URL, or the reason only that item was refused.
type UploadURLResult struct {
	UploadURL UploadURL
	Refusal   error
}

type savedItem struct {
	revision      int64
	storageChange int64
}

// CommitItems saves the items that can be saved in one transaction and returns a result per item id, which must be unique.
func (spaces *Spaces) CommitItems(ctx context.Context, accountID int64, spaceRef int64, commits []ItemCommit) (map[string]ItemCommitResult, error) {
	allowance, err := findActiveUploadAllowance(ctx, spaces.subscriptionTable, accountID)
	if err != nil {
		return nil, err
	}
	if err := spaces.requireOwnedSpace(ctx, accountID, spaceRef); err != nil {
		return nil, err
	}

	results := make(map[string]ItemCommitResult, len(commits))
	commitsToSave, err := spaces.refuseCommitsWithBadUpload(ctx, accountID, spaceRef, commits, results)
	if err != nil {
		return nil, err
	}
	found, err := spaces.spaceTable.UpdateLocked(ctx, accountID, spaceRef, func(space *store.LockedSpace) error {
		return spaces.commitEachItem(ctx, space, allowance, commitsToSave, results)
	})
	if err != nil {
		return nil, fmt.Errorf("commit items: %w", err)
	}
	if !found {
		return nil, ErrSpaceNotFound
	}
	return results, nil
}

// CreateUploadURLs hands out signed URLs for the blobs whose added size fits the storage limit and returns a result per item id, which must be unique.
func (spaces *Spaces) CreateUploadURLs(ctx context.Context, accountID int64, spaceRef int64, requests []UploadRequest) (map[string]UploadURLResult, error) {
	allowance, err := findActiveUploadAllowance(ctx, spaces.subscriptionTable, accountID)
	if err != nil {
		return nil, err
	}
	if err := spaces.requireOwnedSpace(ctx, accountID, spaceRef); err != nil {
		return nil, err
	}

	storedSizes, err := spaces.spaceTable.StoredItemSizes(ctx, accountID, spaceRef, requestedItemIDs(requests))
	if err != nil {
		return nil, err
	}

	results := make(map[string]UploadURLResult, len(requests))
	var pendingUploads []store.PendingUpload
	for _, request := range requests {
		storageChange := request.SizeBytes - storedSizes[request.ItemID]
		if err := checkFitsStorageLimit(allowance, storageChange); err != nil {
			results[request.ItemID] = UploadURLResult{Refusal: err}
			continue
		}
		uploadURL, pendingUpload, err := spaces.signNewUpload(ctx, accountID, spaceRef, request.ItemID, request.SizeBytes)
		if err != nil {
			return nil, err
		}
		allowance.StorageUsedBytes += storageChange
		pendingUploads = append(pendingUploads, pendingUpload)
		results[request.ItemID] = UploadURLResult{UploadURL: uploadURL}
	}
	if len(pendingUploads) == 0 {
		return results, nil
	}
	if err := spaces.spaceTable.AddPendingUploads(ctx, pendingUploads); err != nil {
		return nil, err
	}
	return results, nil
}

func requestedItemIDs(requests []UploadRequest) []string {
	itemIDs := make([]string, 0, len(requests))
	for _, request := range requests {
		itemIDs = append(itemIDs, request.ItemID)
	}
	return itemIDs
}

func (spaces *Spaces) refuseCommitsWithBadUpload(ctx context.Context, accountID int64, spaceRef int64, commits []ItemCommit, results map[string]ItemCommitResult) ([]ItemCommit, error) {
	var commitsToSave []ItemCommit
	for _, commit := range commits {
		if commit.Item.BlobObjectKey != nil {
			err := spaces.checkUploadedBlob(ctx, accountID, spaceRef, commit.Item)
			if isItemRefusal(err) {
				results[commit.Item.ItemID] = ItemCommitResult{Refusal: err}
				continue
			}
			if err != nil {
				return nil, err
			}
		}
		commitsToSave = append(commitsToSave, commit)
	}
	return commitsToSave, nil
}

func (spaces *Spaces) commitEachItem(ctx context.Context, space *store.LockedSpace, allowance store.UploadAllowance, commits []ItemCommit, results map[string]ItemCommitResult) error {
	var totalStorageChange int64
	for _, commit := range commits {
		saved, err := commitItemThatFits(ctx, space, allowance, commit)
		err = spaces.withConflictDownloadURL(ctx, err)
		if isItemRefusal(err) {
			results[commit.Item.ItemID] = ItemCommitResult{Refusal: err}
			continue
		}
		if err != nil {
			return err
		}
		allowance.StorageUsedBytes += saved.storageChange
		totalStorageChange += saved.storageChange
		results[commit.Item.ItemID] = ItemCommitResult{Revision: saved.revision}
	}
	return space.ChangeStorageUsed(ctx, totalStorageChange)
}

func commitItemThatFits(ctx context.Context, space *store.LockedSpace, allowance store.UploadAllowance, commit ItemCommit) (savedItem, error) {
	currentItem, err := findItemAtRevision(ctx, space, commit.Item.ItemID, commit.BaseRevision)
	if err != nil {
		return savedItem{}, err
	}
	storageChange := commit.Item.SizeBytes - currentItem.SizeBytes
	if err := checkFitsStorageLimit(allowance, storageChange); err != nil {
		return savedItem{}, err
	}
	if err := takePendingUpload(ctx, space, commit.Item); err != nil {
		return savedItem{}, err
	}
	revision, err := replaceItem(ctx, space, currentItem, commit.Item)
	if err != nil {
		return savedItem{}, err
	}
	return savedItem{revision: revision, storageChange: storageChange}, nil
}

func isItemRefusal(err error) bool {
	var conflictError *ConflictError
	return errors.As(err, &conflictError) ||
		errors.Is(err, ErrStorageLimitExceeded) ||
		errors.Is(err, ErrUploadNotHandedOut) ||
		errors.Is(err, ErrUploadedSizeMismatched)
}

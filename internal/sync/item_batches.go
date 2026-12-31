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
	uploadedCommits, err := spaces.refuseCommitsWithoutBlob(ctx, accountID, spaceRef, commits, results)
	if err != nil {
		return nil, err
	}
	found, err := spaces.spaceTable.UpdateLocked(ctx, accountID, spaceRef, func(space *store.LockedSpace) error {
		return spaces.commitEachItem(ctx, space, allowance, uploadedCommits, results)
	})
	if err != nil {
		return nil, fmt.Errorf("commit items: %w", err)
	}
	if !found {
		return nil, ErrSpaceNotFound
	}
	return results, nil
}

// CreateUploadURLs hands out signed URLs for the blobs that fit the storage limit and returns a result per item id, which must be unique.
func (spaces *Spaces) CreateUploadURLs(ctx context.Context, accountID int64, spaceRef int64, requests []UploadRequest) (map[string]UploadURLResult, error) {
	allowance, err := findActiveUploadAllowance(ctx, spaces.subscriptionTable, accountID)
	if err != nil {
		return nil, err
	}
	if err := spaces.requireOwnedSpace(ctx, accountID, spaceRef); err != nil {
		return nil, err
	}

	results := make(map[string]UploadURLResult, len(requests))
	var pendingUploads []store.PendingUpload
	for _, request := range requests {
		if err := checkFitsStorageLimit(allowance, request.SizeBytes); err != nil {
			results[request.ItemID] = UploadURLResult{Refusal: err}
			continue
		}
		uploadURL, pendingUpload, err := spaces.signNewUpload(ctx, accountID, spaceRef, request.ItemID, request.SizeBytes)
		if err != nil {
			return nil, err
		}
		allowance.StorageUsedBytes += request.SizeBytes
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

func (spaces *Spaces) refuseCommitsWithoutBlob(ctx context.Context, accountID int64, spaceRef int64, commits []ItemCommit, results map[string]ItemCommitResult) ([]ItemCommit, error) {
	var uploadedCommits []ItemCommit
	for _, commit := range commits {
		if commit.Item.BlobObjectKey != nil {
			err := spaces.checkUploadedBlob(ctx, accountID, spaceRef, commit.Item)
			if refusesOnlyThatItem(err) {
				results[commit.Item.ItemID] = ItemCommitResult{Refusal: err}
				continue
			}
			if err != nil {
				return nil, err
			}
		}
		uploadedCommits = append(uploadedCommits, commit)
	}
	return uploadedCommits, nil
}

func (spaces *Spaces) commitEachItem(ctx context.Context, space *store.LockedSpace, allowance store.UploadAllowance, commits []ItemCommit, results map[string]ItemCommitResult) error {
	var totalStorageChange int64
	for _, commit := range commits {
		revision, storageChange, err := commitItemThatFits(ctx, space, allowance, commit)
		err = spaces.withConflictDownloadURL(ctx, err)
		if refusesOnlyThatItem(err) {
			results[commit.Item.ItemID] = ItemCommitResult{Refusal: err}
			continue
		}
		if err != nil {
			return err
		}
		allowance.StorageUsedBytes += storageChange
		totalStorageChange += storageChange
		results[commit.Item.ItemID] = ItemCommitResult{Revision: revision}
	}
	return space.ChangeStorageUsed(ctx, totalStorageChange)
}

func commitItemThatFits(ctx context.Context, space *store.LockedSpace, allowance store.UploadAllowance, commit ItemCommit) (int64, int64, error) {
	currentItem, err := findItemAtRevision(ctx, space, commit.Item.ItemID, commit.BaseRevision)
	if err != nil {
		return 0, 0, err
	}
	storageChange := commit.Item.SizeBytes - currentItem.SizeBytes
	if err := checkFitsStorageLimit(allowance, storageChange); err != nil {
		return 0, 0, err
	}
	if err := takePendingUpload(ctx, space, commit.Item); err != nil {
		return 0, 0, err
	}
	revision, err := replaceItem(ctx, space, currentItem, commit.Item)
	if err != nil {
		return 0, 0, err
	}
	return revision, storageChange, nil
}

func refusesOnlyThatItem(err error) bool {
	var conflictError *ConflictError
	return errors.As(err, &conflictError) ||
		errors.Is(err, ErrStorageLimitExceeded) ||
		errors.Is(err, ErrUploadNotHandedOut) ||
		errors.Is(err, ErrUploadedSizeMismatched)
}

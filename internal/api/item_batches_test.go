package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/emberr-app/emberr-server/internal/sync"
	"github.com/emberr-app/emberr-server/internal/testutil"
)

func TestBatchWithOneConflictSavesTheOthersAndLeavesTheConflictedItemUnchanged(t *testing.T) {
	server := newTestServer(t)
	account := server.signUp(t)
	space := server.registerSpace(t, account.token, rand.Text(), randomBase64(lockedKeyLength))
	currentUpload := server.uploadBlob(t, account.token, space.SpaceRef, "note", testBlobBytes)
	currentRevision := server.commitItem(t, account.token, space.SpaceRef, "note", newTestNote(currentUpload.ObjectKey, testBlobBytes))
	staleUpload := server.uploadBlob(t, account.token, space.SpaceRef, "note", testBlobBytes)
	staleNote := newTestNote(staleUpload.ObjectKey, testBlobBytes)

	results := server.commitItems(t, account.token, space.SpaceRef, []batchCommitItem{
		{"first", newTestFolder(rand.Text())},
		{"note", staleNote},
		{"last", newTestFolder(rand.Text())},
	})

	requireSaved(t, results[0], "first", currentRevision+1)
	requireRefused(t, results[1], "note", "CONFLICT")
	requireSaved(t, results[2], "last", currentRevision+2)
	conflictItem := results[1].Item
	if conflictItem == nil || conflictItem.Revision != currentRevision {
		t.Fatalf("conflict item = %+v, want the current note at revision %d", conflictItem, currentRevision)
	}
	requireText(t, "conflict downloadUrl", conflictItem.DownloadURL, testutil.FakeDownloadURL(currentUpload.ObjectKey))
	page := server.changes(t, account.token, space.SpaceRef, 0, maxChangesLimit)
	if ids := itemIDs(page.Items); !slices.Equal(ids, []string{"note", "first", "last"}) || page.Items[0].Revision != currentRevision {
		t.Fatalf("changes after the batch = %+v, want the note still at revision %d, then first and last", page, currentRevision)
	}
	requireText(t, "note downloadUrl", page.Items[0].DownloadURL, testutil.FakeDownloadURL(currentUpload.ObjectKey))

	staleNote.BaseRevision = currentRevision
	retryResults := server.commitItems(t, account.token, space.SpaceRef, []batchCommitItem{{"note", staleNote}})
	requireSaved(t, retryResults[0], "note", currentRevision+3)
}

func TestBatchItemsGetRevisionsThatGoUpByOneAndAllComeBackFromChanges(t *testing.T) {
	server := newTestServer(t)
	account := server.signUp(t)
	space := server.registerSpace(t, account.token, rand.Text(), randomBase64(lockedKeyLength))
	firstRevision := server.commitItem(t, account.token, space.SpaceRef, "before", newTestFolder(rand.Text()))
	batchItemIDs := []string{"c", "a", "b"}
	var items []batchCommitItem
	for _, itemID := range batchItemIDs {
		items = append(items, batchCommitItem{itemID, newTestFolder(rand.Text())})
	}

	results := server.commitItems(t, account.token, space.SpaceRef, items)

	page := server.changes(t, account.token, space.SpaceRef, firstRevision, maxChangesLimit)
	if ids := itemIDs(page.Items); !slices.Equal(ids, batchItemIDs) || page.Latest != firstRevision+3 {
		t.Fatalf("changes after the batch = items %v, latest %d; want %v, %d", ids, page.Latest, batchItemIDs, firstRevision+3)
	}
	for position, itemID := range batchItemIDs {
		wantRevision := firstRevision + 1 + int64(position)
		requireSaved(t, results[position], itemID, wantRevision)
		if page.Items[position].Revision != wantRevision {
			t.Errorf("changes gives %s revision %d, want %d", itemID, page.Items[position].Revision, wantRevision)
		}
	}
}

func TestStorageUsedIsRightAfterABatchThatAddsOneItemAndReplacesAnother(t *testing.T) {
	server := newTestServer(t)
	account := server.signUp(t)
	space := server.registerSpace(t, account.token, rand.Text(), randomBase64(lockedKeyLength))
	oldRevision := server.commitItem(t, account.token, space.SpaceRef, "replaced", newTestFolder(rand.Text()))
	replacement := newTestFolderOfSize(testPayloadBytes + 50)
	replacement.BaseRevision = oldRevision

	server.commitItems(t, account.token, space.SpaceRef, []batchCommitItem{
		{"added", newTestFolder(rand.Text())},
		{"replaced", replacement},
	})

	wantUsed := int64(testPayloadBytes + testPayloadBytes + 50)
	if used := server.storageUsed(t, account.token); used != wantUsed {
		t.Fatalf("storage used after the batch = %d, want %d", used, wantUsed)
	}
}

func TestBatchOverTheStorageLimitRefusesOnlyTheItemsThatDoNotFit(t *testing.T) {
	server := newTestServer(t)
	account := server.signUp(t)
	space := server.registerSpace(t, account.token, rand.Text(), randomBase64(lockedKeyLength))
	sameSizeReplacement := newTestFolderOfSize(testPayloadBytes)
	sameSizeReplacement.BaseRevision = server.commitItem(t, account.token, space.SpaceRef, "same-size", newTestFolder(rand.Text()))
	smallerReplacement := newTestFolderOfSize(testPayloadBytes - 100)
	smallerReplacement.BaseRevision = server.commitItem(t, account.token, space.SpaceRef, "smaller", newTestFolder(rand.Text()))
	mostStorageBytes := int64(testStorageLimitBytes + sync.StorageOverflowAboveLimit)
	server.setStorageLimit(t, account, testStorageLimitBytes)
	server.setStorageUsed(t, account, mostStorageBytes-testPayloadBytes)

	results := server.commitItems(t, account.token, space.SpaceRef, []batchCommitItem{
		{"fits", newTestFolder(rand.Text())},
		{"too-much", newTestFolder(rand.Text())},
		{"same-size", sameSizeReplacement},
		{"smaller", smallerReplacement},
	})

	requireSaved(t, results[0], "fits", 3)
	requireRefused(t, results[1], "too-much", "STORAGE_LIMIT_EXCEEDED")
	requireSaved(t, results[2], "same-size", 4)
	requireSaved(t, results[3], "smaller", 5)
	if used := server.storageUsed(t, account.token); used != mostStorageBytes-100 {
		t.Fatalf("storage used after the batch = %d, want %d", used, mostStorageBytes-100)
	}
}

func TestBatchSavesInlineItemsAndABlobItemTogether(t *testing.T) {
	server := newTestServer(t)
	account := server.signUp(t)
	space := server.registerSpace(t, account.token, rand.Text(), randomBase64(lockedKeyLength))
	upload := server.uploadBlob(t, account.token, space.SpaceRef, "note", testBlobBytes)
	folder := newTestFolder(rand.Text())

	results := server.commitItems(t, account.token, space.SpaceRef, []batchCommitItem{
		{"folder", folder},
		{"note", newTestNote(upload.ObjectKey, testBlobBytes)},
	})

	requireSaved(t, results[0], "folder", 1)
	requireSaved(t, results[1], "note", 2)
	page := server.changes(t, account.token, space.SpaceRef, 0, maxChangesLimit)
	if len(page.Items) != 2 {
		t.Fatalf("changes after the batch = %+v, want the folder and the note", page)
	}
	requireText(t, "folder inlinePayload", page.Items[0].InlinePayload, folder.InlinePayload)
	requireText(t, "note downloadUrl", page.Items[1].DownloadURL, testutil.FakeDownloadURL(upload.ObjectKey))
}

func TestEveryUploadURLOfOneRequestCanBeUsedInACommit(t *testing.T) {
	server := newTestServer(t)
	account := server.signUp(t)
	space := server.registerSpace(t, account.token, rand.Text(), randomBase64(lockedKeyLength))
	requestedItems := []batchUploadItem{{"first", testBlobBytes}, {"second", testBlobBytes + 1}}

	uploads := server.requestUploadURLs(t, account.token, space.SpaceRef, requestedItems)

	for position, requestedItem := range requestedItems {
		upload := uploads[position]
		if upload.ItemID != requestedItem.ItemID || upload.Code != "" || testutil.FakeObjectKeyOf(upload.UploadURL) != upload.ObjectKey || upload.ExpiresAt == 0 {
			t.Fatalf("upload URL result %d = %+v, want a URL for %s", position, upload, requestedItem.ItemID)
		}
		server.blobStore.PutObject(upload.ObjectKey, requestedItem.SizeBytes)
		server.commitItem(t, account.token, space.SpaceRef, requestedItem.ItemID, newTestNote(upload.ObjectKey, requestedItem.SizeBytes))
	}
}

func (server testServer) commitItems(t *testing.T, token string, spaceRef int64, items []batchCommitItem) []commitItemResult {
	t.Helper()

	response := server.sendSignedIn(http.MethodPost, fmt.Sprintf("%s/%d/items", spacesPath, spaceRef), token, commitItemsRequest{Items: items})
	if response.Code != http.StatusOK {
		t.Fatalf("commit items: status = %d %s, want 200", response.Code, response.Body)
	}
	var body commitItemsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("read commit items answer: %v", err)
	}
	if len(body.Results) != len(items) {
		t.Fatalf("commit items answered %d results, want %d", len(body.Results), len(items))
	}
	return body.Results
}

func (server testServer) requestUploadURLs(t *testing.T, token string, spaceRef int64, items []batchUploadItem) []uploadURLResult {
	t.Helper()

	response := server.sendSignedIn(http.MethodPost, fmt.Sprintf("%s/%d/upload-urls", spacesPath, spaceRef), token, uploadURLsRequest{Items: items})
	if response.Code != http.StatusOK {
		t.Fatalf("request upload URLs: status = %d %s, want 200", response.Code, response.Body)
	}
	var body uploadURLsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("read upload URLs answer: %v", err)
	}
	t.Cleanup(func() {
		for _, result := range body.Results {
			server.pool.Exec(context.Background(), `DELETE FROM pending_uploads WHERE object_key = $1`, result.ObjectKey)
			server.pool.Exec(context.Background(), `DELETE FROM object_deletions WHERE object_key = $1`, result.ObjectKey)
		}
	})
	if len(body.Results) != len(items) {
		t.Fatalf("request upload URLs answered %d results, want %d", len(body.Results), len(items))
	}
	return body.Results
}

func requireSaved(t *testing.T, result commitItemResult, wantItemID string, wantRevision int64) {
	t.Helper()

	if result.ItemID != wantItemID || result.Revision != wantRevision || result.Code != "" {
		t.Fatalf("result = %+v, want %s saved at revision %d", result, wantItemID, wantRevision)
	}
}

func requireRefused(t *testing.T, result commitItemResult, wantItemID string, wantCode string) {
	t.Helper()

	if result.ItemID != wantItemID || result.Revision != 0 || result.Code != wantCode {
		t.Fatalf("result = %+v, want %s refused with %s", result, wantItemID, wantCode)
	}
}

func newTestFolderOfSize(payloadBytes int) commitItemRequest {
	folder := newTestFolder(rand.Text())
	folder.InlinePayload = randomBase64(payloadBytes)
	return folder
}

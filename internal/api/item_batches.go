package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/emberr-app/emberr-server/internal/store"
	"github.com/emberr-app/emberr-server/internal/sync"
)

const (
	spaceItemsPath      = spacesPath + "/{spaceRef}/items"
	spaceUploadURLsPath = spacesPath + "/{spaceRef}/upload-urls"
	maxBatchItems       = 100
)

type commitItemsRequest struct {
	Items []batchCommitItem `json:"items"`
}

type batchCommitItem struct {
	ItemID string `json:"itemId"`
	commitItemRequest
}

type commitItemsResponse struct {
	Results []commitItemResult `json:"results"`
}

type commitItemResult struct {
	ItemID   string `json:"itemId"`
	Revision int64  `json:"revision,omitempty"`
	itemRefusal
}

type batchUploadURLsRequest struct {
	Items []batchUploadItem `json:"items"`
}

type batchUploadItem struct {
	ItemID    string `json:"itemId"`
	SizeBytes int64  `json:"sizeBytes"`
}

type batchUploadURLsResponse struct {
	Results []batchUploadURLResult `json:"results"`
}

type batchUploadURLResult struct {
	ItemID    string `json:"itemId"`
	ObjectKey string `json:"objectKey,omitempty"`
	UploadURL string `json:"uploadUrl,omitempty"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
	itemRefusal
}

type itemRefusal struct {
	Code    string      `json:"code,omitempty"`
	Message string      `json:"message,omitempty"`
	Item    *store.Item `json:"item,omitempty"`
}

func handleCommitItems(spaces *sync.Spaces) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		spaceRef, err := spaceRefFromPath(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		var request commitItemsRequest
		if err := readJSON(w, r, &request); err != nil {
			writeError(w, r, err)
			return
		}
		commits, refusals, err := itemCommitsFromRequest(request)
		if err != nil {
			writeError(w, r, err)
			return
		}

		results, err := spaces.CommitItems(r.Context(), signedInAccountID(r.Context()), spaceRef, commits)
		if err != nil {
			writeError(w, r, err)
			return
		}
		for itemID, refusal := range refusals {
			results[itemID] = sync.ItemCommitResult{Refusal: refusal}
		}
		writeJSON(w, newCommitItemsResponse(request, results))
	}
}

func handleCreateUploadURLs(spaces *sync.Spaces, maxItemBytes int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		spaceRef, err := spaceRefFromPath(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		var request batchUploadURLsRequest
		if err := readJSON(w, r, &request); err != nil {
			writeError(w, r, err)
			return
		}
		uploads, refusals, err := uploadsFromRequest(request, maxItemBytes)
		if err != nil {
			writeError(w, r, err)
			return
		}

		results, err := spaces.CreateUploadURLs(r.Context(), signedInAccountID(r.Context()), spaceRef, uploads)
		if err != nil {
			writeError(w, r, err)
			return
		}
		for itemID, refusal := range refusals {
			results[itemID] = sync.UploadURLResult{Refusal: refusal}
		}
		writeJSON(w, newBatchUploadURLsResponse(request, results))
	}
}

func itemCommitsFromRequest(request commitItemsRequest) ([]sync.ItemCommit, map[string]error, error) {
	if err := checkBatchSize(len(request.Items)); err != nil {
		return nil, nil, err
	}

	var commits []sync.ItemCommit
	refusals := make(map[string]error)
	seenItemIDs := make(map[string]bool, len(request.Items))
	for _, batchItem := range request.Items {
		if err := checkBatchItemID(batchItem.ItemID, seenItemIDs); err != nil {
			return nil, nil, err
		}
		seenItemIDs[batchItem.ItemID] = true
		item, err := itemFromCommitRequest(batchItem.ItemID, batchItem.commitItemRequest)
		if isTooLargeError(err) {
			refusals[batchItem.ItemID] = err
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		commits = append(commits, sync.ItemCommit{BaseRevision: batchItem.BaseRevision, Item: item})
	}
	return commits, refusals, nil
}

func uploadsFromRequest(request batchUploadURLsRequest, maxItemBytes int64) ([]sync.UploadRequest, map[string]error, error) {
	if err := checkBatchSize(len(request.Items)); err != nil {
		return nil, nil, err
	}

	var uploads []sync.UploadRequest
	refusals := make(map[string]error)
	seenItemIDs := make(map[string]bool, len(request.Items))
	for _, batchItem := range request.Items {
		if err := checkBatchItemID(batchItem.ItemID, seenItemIDs); err != nil {
			return nil, nil, err
		}
		seenItemIDs[batchItem.ItemID] = true
		err := checkBlobSize(batchItem.SizeBytes, maxItemBytes)
		if isTooLargeError(err) {
			refusals[batchItem.ItemID] = err
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		uploads = append(uploads, sync.UploadRequest{ItemID: batchItem.ItemID, SizeBytes: batchItem.SizeBytes})
	}
	return uploads, refusals, nil
}

func checkBatchSize(itemCount int) error {
	if itemCount < 1 || itemCount > maxBatchItems {
		return newBadRequestError(fmt.Sprintf("items must hold 1 to %d items", maxBatchItems))
	}
	return nil
}

func checkBatchItemID(itemID string, seenItemIDs map[string]bool) error {
	if err := checkSyncID("itemId", itemID); err != nil {
		return err
	}
	if seenItemIDs[itemID] {
		return newBadRequestError("items must not hold the same itemId twice")
	}
	return nil
}

func isTooLargeError(err error) bool {
	var requestError *apiError
	return errors.As(err, &requestError) && requestError.statusCode == http.StatusRequestEntityTooLarge
}

func newCommitItemsResponse(request commitItemsRequest, results map[string]sync.ItemCommitResult) commitItemsResponse {
	response := commitItemsResponse{Results: make([]commitItemResult, 0, len(request.Items))}
	for _, batchItem := range request.Items {
		result := results[batchItem.ItemID]
		response.Results = append(response.Results, commitItemResult{
			ItemID:      batchItem.ItemID,
			Revision:    result.Revision,
			itemRefusal: newItemRefusal(result.Refusal),
		})
	}
	return response
}

func newBatchUploadURLsResponse(request batchUploadURLsRequest, results map[string]sync.UploadURLResult) batchUploadURLsResponse {
	response := batchUploadURLsResponse{Results: make([]batchUploadURLResult, 0, len(request.Items))}
	for _, batchItem := range request.Items {
		result := results[batchItem.ItemID]
		response.Results = append(response.Results, batchUploadURLResult{
			ItemID:      batchItem.ItemID,
			ObjectKey:   result.UploadURL.ObjectKey,
			UploadURL:   result.UploadURL.URL,
			ExpiresAt:   result.UploadURL.ExpiresAt,
			itemRefusal: newItemRefusal(result.Refusal),
		})
	}
	return response
}

func newItemRefusal(refusal error) itemRefusal {
	if refusal == nil {
		return itemRefusal{}
	}
	var conflictError *sync.ConflictError
	if errors.As(refusal, &conflictError) {
		conflict := newConflictResponse(conflictError)
		return itemRefusal{Code: conflict.Code, Message: conflict.Message, Item: conflict.Item}
	}
	responseError := apiErrorFor(refusal)
	return itemRefusal{Code: responseError.Code, Message: responseError.Message}
}

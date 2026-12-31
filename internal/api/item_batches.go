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

type uploadURLsRequest struct {
	Items []batchUploadItem `json:"items"`
}

type batchUploadItem struct {
	ItemID    string `json:"itemId"`
	SizeBytes int64  `json:"sizeBytes"`
}

type uploadURLsResponse struct {
	Results []uploadURLResult `json:"results"`
}

type uploadURLResult struct {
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
		commits, refusals, err := checkCommitItemsRequest(request)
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
		var request uploadURLsRequest
		if err := readJSON(w, r, &request); err != nil {
			writeError(w, r, err)
			return
		}
		uploads, refusals, err := checkUploadURLsRequest(request, maxItemBytes)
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
		writeJSON(w, newUploadURLsResponse(request, results))
	}
}

func checkCommitItemsRequest(request commitItemsRequest) ([]sync.ItemCommit, map[string]error, error) {
	itemIDs := make([]string, 0, len(request.Items))
	for _, batchItem := range request.Items {
		itemIDs = append(itemIDs, batchItem.ItemID)
	}
	if err := checkBatchItemIDs(itemIDs); err != nil {
		return nil, nil, err
	}

	var commits []sync.ItemCommit
	refusals := make(map[string]error)
	for _, batchItem := range request.Items {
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

func checkUploadURLsRequest(request uploadURLsRequest, maxItemBytes int64) ([]sync.UploadRequest, map[string]error, error) {
	itemIDs := make([]string, 0, len(request.Items))
	for _, batchItem := range request.Items {
		itemIDs = append(itemIDs, batchItem.ItemID)
	}
	if err := checkBatchItemIDs(itemIDs); err != nil {
		return nil, nil, err
	}

	var uploads []sync.UploadRequest
	refusals := make(map[string]error)
	for _, batchItem := range request.Items {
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

func checkBatchItemIDs(itemIDs []string) error {
	if len(itemIDs) < 1 || len(itemIDs) > maxBatchItems {
		return newBadRequestError(fmt.Sprintf("items must hold 1 to %d items", maxBatchItems))
	}
	seenItemIDs := make(map[string]bool, len(itemIDs))
	for _, itemID := range itemIDs {
		if err := checkSyncID("itemId", itemID); err != nil {
			return err
		}
		if seenItemIDs[itemID] {
			return newBadRequestError("items must not hold the same itemId twice")
		}
		seenItemIDs[itemID] = true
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

func newUploadURLsResponse(request uploadURLsRequest, results map[string]sync.UploadURLResult) uploadURLsResponse {
	response := uploadURLsResponse{Results: make([]uploadURLResult, 0, len(request.Items))}
	for _, batchItem := range request.Items {
		result := results[batchItem.ItemID]
		response.Results = append(response.Results, uploadURLResult{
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
		return itemRefusal(newConflictResponse(conflictError))
	}
	responseError := apiErrorFor(refusal)
	return itemRefusal{Code: responseError.Code, Message: responseError.Message}
}

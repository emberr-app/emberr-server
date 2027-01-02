package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/emberr-app/emberr-server/internal/auth"
	"github.com/emberr-app/emberr-server/internal/blob"
	"github.com/emberr-app/emberr-server/internal/store"
	"github.com/emberr-app/emberr-server/internal/sync"
)

type apiError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	statusCode int
}

func (err *apiError) Error() string {
	return err.Code + ": " + err.Message
}

type conflictResponse struct {
	Code    string      `json:"code"`
	Message string      `json:"message"`
	Item    *store.Item `json:"item,omitempty"`
}

func newConflictResponse(conflictError *sync.ConflictError) conflictResponse {
	return conflictResponse{
		Code:    "CONFLICT",
		Message: "the item changed on the server, pull the changes and try again",
		Item:    conflictError.CurrentItem,
	}
}

func newBadRequestError(message string) *apiError {
	return &apiError{Code: "BAD_REQUEST", Message: message, statusCode: http.StatusBadRequest}
}

var (
	errRequestTooLarge  = &apiError{Code: "REQUEST_TOO_LARGE", Message: "request body is too large", statusCode: http.StatusRequestEntityTooLarge}
	errTooManyRequests  = &apiError{Code: "TOO_MANY_REQUESTS", Message: "too many attempts, try again later", statusCode: http.StatusTooManyRequests}
	errInternal         = &apiError{Code: "INTERNAL_ERROR", Message: "something went wrong", statusCode: http.StatusInternalServerError}
	errWrongPassword    = &apiError{Code: "INVALID_PASSWORD", Message: "email or password is wrong", statusCode: http.StatusUnauthorized}
	errWrongEmailCode   = &apiError{Code: "INCORRECT_CODE", Message: "the email code is wrong", statusCode: http.StatusUnauthorized}
	errExpiredEmailCode = &apiError{Code: "EXPIRED_CODE", Message: "the email code has expired, ask for a new one", statusCode: http.StatusGone}
	errInvalidToken     = &apiError{Code: "INVALID_TOKEN", Message: "sign in again", statusCode: http.StatusUnauthorized}
	errDeviceSignedOut  = &apiError{Code: "DEVICE_SIGNED_OUT", Message: "this device was signed out", statusCode: http.StatusUnauthorized}
	errUpgradeRequired  = &apiError{Code: "UPGRADE_REQUIRED", Message: "this app version is too old, update the app", statusCode: http.StatusUpgradeRequired}
	errSessionNotFound  = &apiError{Code: "NOT_FOUND", Message: "no such session on this account", statusCode: http.StatusNotFound}
	errEmailAlreadyUsed = &apiError{Code: "EMAIL_ALREADY_USED", Message: "another account already uses this email", statusCode: http.StatusForbidden}
	errInviteOnly       = &apiError{Code: "INVITE_ONLY", Message: "Emberr Cloud is invite-only for now", statusCode: http.StatusForbidden}
	errSpaceNotFound    = &apiError{Code: "NOT_FOUND", Message: "no such space on this account", statusCode: http.StatusNotFound}
	errItemNotFound     = &apiError{Code: "NOT_FOUND", Message: "no such item in this space", statusCode: http.StatusNotFound}
	errMediaNotFound    = &apiError{Code: "NOT_FOUND", Message: "no such media file on this account", statusCode: http.StatusNotFound}
	errNoteNotFound     = &apiError{Code: "NOT_FOUND", Message: "no such live NOTE or DAILY item in this space", statusCode: http.StatusNotFound}
	errNoCommittedMedia = &apiError{Code: "NOT_FOUND", Message: "no committed media file with this id on this account", statusCode: http.StatusNotFound}
	errMediaLockMissing = &apiError{Code: "NOT_FOUND", Message: "no such media lock in this space", statusCode: http.StatusNotFound}
	errMediaTooLarge    = &apiError{Code: "REQUEST_TOO_LARGE", Message: fmt.Sprintf("a media file must be at most %d bytes", sync.MaxMediaBytes), statusCode: http.StatusRequestEntityTooLarge}
	errPayloadTooLarge  = &apiError{Code: "REQUEST_TOO_LARGE", Message: "inlinePayload must be at most 1 MiB", statusCode: http.StatusRequestEntityTooLarge}
	errNoSubscription   = &apiError{Code: "NO_ACTIVE_SUBSCRIPTION", Message: "the trial or plan has ended, the cloud copy is read-only", statusCode: http.StatusPaymentRequired}
	errStorageLimit     = &apiError{Code: "STORAGE_LIMIT_EXCEEDED", Message: "this upload would go over the storage limit", statusCode: http.StatusUpgradeRequired}
	errBadSessionID     = newBadRequestError("id is not a session id")
	errMissingEmailCode = newBadRequestError("code is missing")
	errUnknownUpload    = newBadRequestError("objectKey was not handed out for this item or has expired, ask for a new upload URL")
	errUploadSizeWrong  = newBadRequestError("the uploaded object is missing or its size is not sizeBytes")
	errMediaIncomplete  = newBadRequestError("some pieces are missing or have another size, or the upload started over, ask for upload URLs again")
)

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var conflictError *sync.ConflictError
	if errors.As(err, &conflictError) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(newConflictResponse(conflictError))
		return
	}

	responseError := apiErrorFor(err)
	if responseError == errInternal {
		slog.ErrorContext(r.Context(), "request failed", "route", r.Pattern, "error", blob.WithoutRequestURL(err))
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(responseError.statusCode)
	json.NewEncoder(w).Encode(responseError)
}

func apiErrorFor(err error) *apiError {
	var responseError *apiError
	var bodyTooLargeError *http.MaxBytesError
	switch {
	case errors.As(err, &responseError):
		return responseError
	case errors.As(err, &bodyTooLargeError):
		return errRequestTooLarge
	case errors.Is(err, auth.ErrTooManyAttempts):
		return errTooManyRequests
	case errors.Is(err, auth.ErrWrongLoginKey):
		return errWrongPassword
	case errors.Is(err, auth.ErrWrongEmailCode):
		return errWrongEmailCode
	case errors.Is(err, auth.ErrNoActiveEmailCode):
		return errExpiredEmailCode
	case errors.Is(err, auth.ErrInvalidSession):
		return errInvalidToken
	case errors.Is(err, auth.ErrDeviceSignedOut):
		return errDeviceSignedOut
	case errors.Is(err, auth.ErrSessionNotFound):
		return errSessionNotFound
	case errors.Is(err, auth.ErrMalformedSessionID):
		return errBadSessionID
	case errors.Is(err, auth.ErrEmailAlreadyUsed):
		return errEmailAlreadyUsed
	case errors.Is(err, auth.ErrInviteOnly):
		return errInviteOnly
	case errors.Is(err, auth.ErrEmailCodeMissing):
		return errMissingEmailCode
	case errors.Is(err, sync.ErrSpaceNotFound):
		return errSpaceNotFound
	case errors.Is(err, sync.ErrItemNotFound):
		return errItemNotFound
	case errors.Is(err, sync.ErrUploadNotHandedOut):
		return errUnknownUpload
	case errors.Is(err, sync.ErrUploadedSizeMismatched):
		return errUploadSizeWrong
	case errors.Is(err, sync.ErrMediaNotFound):
		return errMediaNotFound
	case errors.Is(err, sync.ErrMediaTooLarge):
		return errMediaTooLarge
	case errors.Is(err, sync.ErrMediaUploadIncomplete):
		return errMediaIncomplete
	case errors.Is(err, sync.ErrNoteNotFound):
		return errNoteNotFound
	case errors.Is(err, sync.ErrCommittedMediaNotFound):
		return errNoCommittedMedia
	case errors.Is(err, sync.ErrMediaLockNotFound):
		return errMediaLockMissing
	case errors.Is(err, sync.ErrNoActiveSubscription):
		return errNoSubscription
	case errors.Is(err, sync.ErrStorageLimitExceeded):
		return errStorageLimit
	default:
		return errInternal
	}
}

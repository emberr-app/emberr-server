package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/emberr-app/emberr-server/internal/store"
)

const (
	sessionTokenLength            = 32
	sessionLastUsedUpdateInterval = time.Minute
)

var (
	ErrInvalidSession     = errors.New("invalid session")
	ErrDeviceSignedOut    = errors.New("device was signed out on purpose")
	ErrSessionNotFound    = errors.New("session not found")
	ErrMalformedSessionID = errors.New("malformed session id")
)

type SessionDetails struct {
	ID         string `json:"id"`
	DeviceName string `json:"deviceName"`
	CreatedAt  int64  `json:"createdAt"`
	LastUsedAt int64  `json:"lastUsedAt"`
	IsCurrent  bool   `json:"isCurrent"`
}

// Sessions checks, lists and ends the sessions of signed-in devices.
type Sessions struct {
	sessionTable         store.SessionTable
	signedOutDeviceTable store.SignedOutDeviceTable
}

// NewSessions returns the session service on the given database.
func NewSessions(pool *pgxpool.Pool) *Sessions {
	return &Sessions{
		sessionTable:         store.NewSessionTable(pool),
		signedOutDeviceTable: store.NewSignedOutDeviceTable(pool),
	}
}

func newSessionToken() (string, []byte) {
	tokenBytes := make([]byte, sessionTokenLength)
	rand.Read(tokenBytes)
	token := base64.URLEncoding.EncodeToString(tokenBytes)
	return token, hashSessionToken(token)
}

func hashSessionToken(token string) []byte {
	tokenHash := sha256.Sum256([]byte(token))
	return tokenHash[:]
}

// AccountForToken returns the token's account, ErrDeviceSignedOut when its session was ended on purpose, or ErrInvalidSession when nothing is known about it.
func (sessions *Sessions) AccountForToken(ctx context.Context, token string) (int64, error) {
	if token == "" {
		return 0, ErrInvalidSession
	}
	tokenHash := hashSessionToken(token)
	session, found, err := sessions.sessionTable.Find(ctx, tokenHash)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, sessions.errorForMissingSession(ctx, tokenHash)
	}

	now := time.Now()
	if now.Sub(session.LastUsedAt) >= sessionLastUsedUpdateInterval {
		if err := sessions.sessionTable.MarkUsed(ctx, tokenHash, now); err != nil {
			return 0, err
		}
	}
	return session.AccountID, nil
}

func (sessions *Sessions) errorForMissingSession(ctx context.Context, tokenHash []byte) error {
	signedOut, err := sessions.signedOutDeviceTable.Contains(ctx, tokenHash)
	if err != nil {
		return err
	}
	if signedOut {
		return ErrDeviceSignedOut
	}
	return ErrInvalidSession
}

// List returns every session of the account and marks the one the current token belongs to.
func (sessions *Sessions) List(ctx context.Context, accountID int64, currentToken string) ([]SessionDetails, error) {
	summaries, err := sessions.sessionTable.ListForAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}
	currentTokenHash := hashSessionToken(currentToken)
	details := make([]SessionDetails, 0, len(summaries))
	for _, summary := range summaries {
		details = append(details, SessionDetails{
			ID:         base64.RawURLEncoding.EncodeToString(summary.TokenHash),
			DeviceName: summary.DeviceName,
			CreatedAt:  summary.CreatedAt.UnixMicro(),
			LastUsedAt: summary.LastUsedAt.UnixMicro(),
			IsCurrent:  bytes.Equal(summary.TokenHash, currentTokenHash),
		})
	}
	return details, nil
}

// SignOut ends the account's session with this id, which may be the current one.
func (sessions *Sessions) SignOut(ctx context.Context, accountID int64, sessionID string) error {
	tokenHash, err := base64.RawURLEncoding.DecodeString(sessionID)
	if err != nil || len(tokenHash) != sha256.Size {
		return ErrMalformedSessionID
	}
	signedOut, err := sessions.sessionTable.SignOut(ctx, tokenHash, accountID)
	if err != nil {
		return err
	}
	if !signedOut {
		return ErrSessionNotFound
	}
	return nil
}

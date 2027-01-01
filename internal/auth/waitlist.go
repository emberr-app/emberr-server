package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/emberr-app/emberr-server/internal/store"
)

const (
	waitlistLimitKey            = "waitlist"
	waitlistLimitForWholeServer = 1000
	waitlistLimitWindow         = 24 * time.Hour
)

var (
	ErrInviteOnly      = errors.New("email is not invited")
	ErrEmailHasAccount = errors.New("this email already has an account")
)

// Waitlist lets people ask to join the beta and invites them by email.
type Waitlist struct {
	waitlistTable  store.WaitlistTable
	accountTable   store.AccountTable
	rateLimits     store.RateLimitTable
	mailSender     MailSender
	emailProtector EmailProtector
}

// WaitingPerson is someone who asked to join the beta and is not invited yet.
type WaitingPerson struct {
	Email    string
	Devices  []string
	JoinedAt time.Time
}

// InviteResult says how far a round of invites got.
type InviteResult struct {
	InvitedCount      int
	StillWaitingCount int
}

// NewWaitlist returns the beta waiting list, which sends its invites with mailSender.
func NewWaitlist(pool *pgxpool.Pool, mailSender MailSender, emailProtector EmailProtector) *Waitlist {
	return &Waitlist{
		waitlistTable:  store.NewWaitlistTable(pool),
		accountTable:   store.NewAccountTable(pool),
		rateLimits:     store.NewRateLimitTable(pool),
		mailSender:     mailSender,
		emailProtector: emailProtector,
	}
}

// Join puts a new email on the list, and quietly saves nothing when it is already there or has an account.
func (waitlist *Waitlist) Join(ctx context.Context, email string, devices []string) error {
	if err := countOrRefuse(ctx, waitlist.rateLimits, waitlistLimitKey, waitlistLimitForWholeServer, waitlistLimitWindow, time.Now()); err != nil {
		return err
	}
	return waitlist.waitlistTable.AddIfNew(ctx, waitlist.emailProtector.Protect(email), devices)
}

// ListWaiting returns everyone who waits for an invite, longest waiting first.
func (waitlist *Waitlist) ListWaiting(ctx context.Context) ([]WaitingPerson, error) {
	entries, err := waitlist.waitlistTable.ListWaiting(ctx)
	if err != nil {
		return nil, err
	}
	var people []WaitingPerson
	for _, entry := range entries {
		email, err := waitlist.decryptEmail(entry.Email)
		if err != nil {
			return nil, err
		}
		people = append(people, WaitingPerson{Email: email, Devices: entry.Devices, JoinedAt: time.UnixMicro(entry.CreatedAt)})
	}
	return people, nil
}

// CountUnusedInvites returns how many invited people have not signed up yet.
func (waitlist *Waitlist) CountUnusedInvites(ctx context.Context) (int, error) {
	return waitlist.waitlistTable.CountUnusedInvites(ctx)
}

// Invite emails an invite to any address without an account, whether or not it is on the list or already invited.
func (waitlist *Waitlist) Invite(ctx context.Context, email string) error {
	protectedEmail := waitlist.emailProtector.Protect(email)
	accountExists, err := waitlist.accountTable.ExistsForEmailHash(ctx, protectedEmail.Hash)
	if err != nil {
		return err
	}
	if accountExists {
		return ErrEmailHasAccount
	}
	return waitlist.sendInvite(ctx, NormalizeEmail(email), protectedEmail)
}

// InviteLongestWaiting invites up to count people and stops at the first failure, with a result that also counts the invites sent before it.
func (waitlist *Waitlist) InviteLongestWaiting(ctx context.Context, count int) (InviteResult, error) {
	entries, err := waitlist.waitlistTable.ListWaiting(ctx)
	if err != nil {
		return InviteResult{}, err
	}
	result := InviteResult{StillWaitingCount: len(entries)}
	for _, entry := range entries[:min(count, len(entries))] {
		email, err := waitlist.decryptEmail(entry.Email)
		if err != nil {
			return result, err
		}
		if err := waitlist.sendInvite(ctx, email, entry.Email); err != nil {
			return result, err
		}
		result.InvitedCount++
		result.StillWaitingCount--
	}
	return result, nil
}

func (waitlist *Waitlist) sendInvite(ctx context.Context, email string, protectedEmail store.ProtectedEmail) error {
	if err := waitlist.mailSender.Send(ctx, email, inviteEmailSubject, inviteEmailBody); err != nil {
		return fmt.Errorf("send invite email: %w", err)
	}
	return waitlist.waitlistTable.MarkInvited(ctx, protectedEmail)
}

func (waitlist *Waitlist) decryptEmail(protectedEmail store.ProtectedEmail) (string, error) {
	return waitlist.emailProtector.Decrypt(EncryptedEmail{Ciphertext: protectedEmail.Ciphertext, Nonce: protectedEmail.Nonce})
}

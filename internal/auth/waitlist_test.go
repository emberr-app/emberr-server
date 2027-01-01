package auth

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/emberr-app/emberr-server/internal/store"
	"github.com/emberr-app/emberr-server/internal/testutil"
)

func TestInvitesGoToTheLongestWaitingAndStopAtAFailedEmail(t *testing.T) {
	pool := testutil.OpenThrowawayDatabase(t)
	if err := store.ApplyMigrations(pool, "../../migrations"); err != nil {
		t.Fatal(err)
	}
	const (
		newest      = "newest@example.com"
		middle      = "middle@example.com"
		oldest      = "oldest@example.com"
		withAccount = "account@example.com"
	)
	emailProtector := NewEmailProtector(testEncryptionKey, testHashKey)
	failingMailSender := &testutil.FakeMailSender{}
	failingMailSender.FailSendsTo(middle)
	failingWaitlist := NewWaitlist(pool, failingMailSender, emailProtector)
	addWaitingPerson(t, pool, failingWaitlist, newest, time.Hour)
	addWaitingPerson(t, pool, failingWaitlist, oldest, 3*time.Hour)
	addWaitingPerson(t, pool, failingWaitlist, middle, 2*time.Hour)
	addWaitingPerson(t, pool, failingWaitlist, withAccount, 4*time.Hour)
	addAccountWithEmail(t, pool, emailProtector, withAccount)

	result, err := failingWaitlist.InviteLongestWaiting(t.Context(), 3)

	if err == nil || result.InvitedCount != 1 {
		t.Fatalf("with a failing email: invited %d with error %v, want 1 and an error", result.InvitedCount, err)
	}
	requireOnlyInviteSentTo(t, failingMailSender, oldest)
	requireInvited(t, failingWaitlist, oldest, true)
	requireInvited(t, failingWaitlist, middle, false)
	requireInvited(t, failingWaitlist, newest, false)

	workingMailSender := &testutil.FakeMailSender{}
	workingWaitlist := NewWaitlist(pool, workingMailSender, emailProtector)
	result, err = workingWaitlist.InviteLongestWaiting(t.Context(), 1)

	if err != nil || result.InvitedCount != 1 || result.StillWaitingCount != 1 {
		t.Fatalf("second run: result %+v with error %v, want 1 invited, 1 still waiting and no error", result, err)
	}
	requireOnlyInviteSentTo(t, workingMailSender, middle)
	requireInvited(t, workingWaitlist, middle, true)
	requireInvited(t, workingWaitlist, newest, false)
}

func addWaitingPerson(t *testing.T, pool *pgxpool.Pool, waitlist *Waitlist, email string, waitedFor time.Duration) {
	t.Helper()

	if err := waitlist.Join(t.Context(), email, []string{"android"}); err != nil {
		t.Fatalf("join the waiting list: %v", err)
	}
	_, err := pool.Exec(t.Context(), `UPDATE beta_waitlist SET created_at = $2 WHERE email_hash = $1`,
		waitlist.emailProtector.Hash(email), time.Now().Add(-waitedFor).UnixMicro())
	if err != nil {
		t.Fatalf("set the joined time: %v", err)
	}
}

func addAccountWithEmail(t *testing.T, pool *pgxpool.Pool, emailProtector EmailProtector, email string) {
	t.Helper()

	encryptedEmail := emailProtector.Encrypt(email)
	_, err := pool.Exec(t.Context(),
		`INSERT INTO accounts (email_hash, encrypted_email, encrypted_email_nonce) VALUES ($1, $2, $3)`,
		emailProtector.Hash(email), encryptedEmail.Ciphertext, encryptedEmail.Nonce,
	)
	if err != nil {
		t.Fatalf("insert account: %v", err)
	}
}

func requireOnlyInviteSentTo(t *testing.T, mailSender *testutil.FakeMailSender, email string) {
	t.Helper()

	sentMails := mailSender.SentMails()
	if len(sentMails) != 1 || sentMails[0].ToEmail != email || sentMails[0].Subject != inviteEmailSubject {
		t.Fatalf("sent emails = %+v, want one invite to %s", sentMails, email)
	}
}

func requireInvited(t *testing.T, waitlist *Waitlist, email string, want bool) {
	t.Helper()

	invited, err := waitlist.waitlistTable.IsInvited(t.Context(), waitlist.emailProtector.Hash(email))
	if err != nil {
		t.Fatal(err)
	}
	if invited != want {
		t.Fatalf("%s is invited = %v, want %v", email, invited, want)
	}
}

package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/emberr-app/emberr-server/internal/auth"
	"github.com/emberr-app/emberr-server/internal/plans"
	"github.com/emberr-app/emberr-server/internal/store"
)

func TestSignupWithoutAnInviteIsRefusedAndSendsNoEmail(t *testing.T) {
	server := newTestServer(t)
	unknownEmail := randomTestEmail()
	waitingEmail := randomTestEmail()
	server.joinWaitlist(t, waitingEmail, "android")

	for situation, email := range map[string]string{"unknown": unknownEmail, "waiting": waitingEmail} {
		codeResponse := requestEmailCode(server.router, randomClientAddress(), email, "signup")
		requireErrorCode(t, codeResponse, http.StatusForbidden, "INVITE_ONLY")

		signupResponse := server.send(http.MethodPost, signupPath, newTestSignupRequest(email, "000000"))
		if signupResponse.Code == http.StatusOK || server.accountExists(t, email) {
			t.Errorf("%s email: signup answered %d and account exists = %v, want no account", situation, signupResponse.Code, server.accountExists(t, email))
		}
	}
	if sentMails := server.mailSender.SentMails(); len(sentMails) != 0 {
		t.Errorf("%d emails were sent, want none", len(sentMails))
	}
}

func TestARightCodeCreatesNoAccountOnceTheInviteIsGone(t *testing.T) {
	server := newTestServer(t)
	email := randomTestEmail()
	server.requestSignupCode(t, email)
	removeFromWaitlist(server.pool, server.emailProtector.Hash(email))

	response := server.send(http.MethodPost, signupPath, newTestSignupRequest(email, server.latestCode(t, email)))

	requireErrorCode(t, response, http.StatusForbidden, "INVITE_ONLY")
	if server.accountExists(t, email) {
		t.Fatal("an account was created without an invite")
	}
}

func TestInvitedSignupStartsTheBetaPlanAndUsesUpTheInvite(t *testing.T) {
	server := newTestServer(t)

	account := server.signUp(t)

	subscription := server.accountDetails(t, account.token).Subscription
	if subscription.Plan != plans.Beta.Name || subscription.StorageLimitBytes != plans.Beta.StorageLimitBytes {
		t.Errorf("subscription = %+v, want the beta plan with %d bytes", subscription, plans.Beta.StorageLimitBytes)
	}
	if _, found := server.savedDevices(t, account.email); found {
		t.Error("the person is still on the waiting list after signing up")
	}
	codeResponse := requestEmailCode(server.router, randomClientAddress(), account.email, "signup")
	requireErrorCode(t, codeResponse, http.StatusForbidden, "INVITE_ONLY")
}

func TestJoiningTheWaitlistGivesTheSameAnswerAndSavesOnlyNewEmails(t *testing.T) {
	server := newTestServer(t)
	account := server.signUp(t)
	newEmail := randomTestEmail()

	newResponse := server.joinWaitlist(t, newEmail, "android", "linux")
	repeatedResponse := server.joinWaitlist(t, newEmail, "windows")
	existingAccountResponse := server.joinWaitlist(t, account.email, "android")

	for situation, response := range map[string]*httptest.ResponseRecorder{"new": newResponse, "repeated": repeatedResponse, "existing account": existingAccountResponse} {
		if response.Code != http.StatusOK || response.Body.Len() != 0 {
			t.Errorf("%s email: answer = %d %q, want an empty 200", situation, response.Code, response.Body)
		}
	}
	if devices, _ := server.savedDevices(t, newEmail); !slices.Equal(devices, []string{"android", "linux"}) {
		t.Errorf("devices after a repeat = %v, want the first ones [android linux]", devices)
	}
	if _, found := server.savedDevices(t, account.email); found {
		t.Error("an email with an account was put on the waiting list")
	}
}

func TestJoiningTheWaitlistRefusesWrongDevices(t *testing.T) {
	server := newTestServer(t)

	for _, devices := range [][]string{nil, {"ios"}, {"android", "android"}} {
		response := server.joinWaitlist(t, randomTestEmail(), devices...)
		requireErrorCode(t, response, http.StatusBadRequest, "BAD_REQUEST")
	}
}

func TestOnlyTheWebsiteMayReadWaitlistAnswersInABrowser(t *testing.T) {
	server := newTestServer(t)

	for _, origin := range []string{"https://emberr.app", "https://other.example"} {
		response := server.sendWaitlistRequestFromOrigin(http.MethodPost, origin)
		if allowedOrigin := response.Header().Get("Access-Control-Allow-Origin"); allowedOrigin != "https://emberr.app" {
			t.Errorf("request from %s: allowed origin = %q, want only https://emberr.app", origin, allowedOrigin)
		}
	}

	otherRoute := requestEmailCode(server.router, randomClientAddress(), randomTestEmail(), "recover")
	if allowedOrigin := otherRoute.Header().Get("Access-Control-Allow-Origin"); allowedOrigin != "" {
		t.Errorf("email-code route allows the origin %q, want none", allowedOrigin)
	}
}

func TestTheBrowserMayAskBeforeTheWebsiteSendsTheWaitlistForm(t *testing.T) {
	server := newTestServer(t)

	response := server.sendWaitlistRequestFromOrigin(http.MethodOptions, "https://emberr.app")

	if response.Code != http.StatusNoContent {
		t.Errorf("status = %d, want %d", response.Code, http.StatusNoContent)
	}
	wantHeaders := map[string]string{
		"Access-Control-Allow-Origin":  "https://emberr.app",
		"Access-Control-Allow-Methods": "POST",
		"Access-Control-Allow-Headers": "Content-Type",
	}
	for name, want := range wantHeaders {
		if value := response.Header().Get(name); value != want {
			t.Errorf("%s = %q, want %q", name, value, want)
		}
	}
}

func TestAFailedSignupKeepsTheInvite(t *testing.T) {
	server := newTestServer(t)
	account := server.signUp(t)
	inviteTestEmail(t, server.pool, server.emailProtector, account.email)
	protectedEmail := server.emailProtector.Protect(account.email)

	err := store.NewAccountTable(server.pool).CreateWithSession(t.Context(), store.NewAccount{
		EmailHash:           protectedEmail.Hash,
		EncryptedEmail:      protectedEmail.Ciphertext,
		EncryptedEmailNonce: protectedEmail.Nonce,
	})
	if err == nil {
		t.Fatal("a second account with the same email was created")
	}

	invited, err := store.NewWaitlistTable(server.pool).IsInvited(t.Context(), protectedEmail.Hash)
	if err != nil {
		t.Fatal(err)
	}
	if !invited {
		t.Fatal("the failed signup used up the invite")
	}
}

func TestAnAddressMayAskTenTimesAnHourToJoinTheWaitlist(t *testing.T) {
	const requestsPerHour = 10
	server := newTestServer(t)
	remoteAddress := randomClientAddress()

	for range requestsPerHour {
		response := server.sendFrom(remoteAddress, http.MethodPost, waitlistPath, "", joinWaitlistRequest{})
		requireErrorCode(t, response, http.StatusBadRequest, "BAD_REQUEST")
	}
	response := server.sendFrom(remoteAddress, http.MethodPost, waitlistPath, "", joinWaitlistRequest{})
	requireErrorCode(t, response, http.StatusTooManyRequests, "TOO_MANY_REQUESTS")

	var windowEndsAt int64
	limitKey := "ip:" + addressForLimits(netip.MustParseAddrPort(remoteAddress).Addr()) + ":" + waitlistPath
	if err := server.pool.QueryRow(t.Context(), `SELECT window_ends_at FROM rate_limits WHERE limit_key = $1`, limitKey).Scan(&windowEndsAt); err != nil {
		t.Fatalf("load the limit's window: %v", err)
	}
	wantWindowEnd := time.Now().Add(time.Hour)
	if difference := time.UnixMicro(windowEndsAt).Sub(wantWindowEnd).Abs(); difference > time.Minute {
		t.Errorf("the limit ends %s, want about %s", time.UnixMicro(windowEndsAt), wantWindowEnd)
	}
}

func TestTheWaitlistTakesAThousandRequestsADay(t *testing.T) {
	server := newTestServer(t)
	refusedEmail := randomTestEmail()
	_, err := server.pool.Exec(t.Context(),
		`INSERT INTO rate_limits (limit_key, attempt_count, window_ends_at) VALUES ('waitlist', 999, $1)
		ON CONFLICT (limit_key) DO UPDATE SET attempt_count = EXCLUDED.attempt_count, window_ends_at = EXCLUDED.window_ends_at`,
		time.Now().Add(time.Hour).UnixMicro(),
	)
	if err != nil {
		t.Fatalf("set the day's request count: %v", err)
	}

	lastAllowed := server.joinWaitlist(t, randomTestEmail(), "android")
	refused := server.joinWaitlist(t, refusedEmail, "android")

	if lastAllowed.Code != http.StatusOK {
		t.Errorf("request 1,000 answered %d, want 200", lastAllowed.Code)
	}
	requireErrorCode(t, refused, http.StatusTooManyRequests, "TOO_MANY_REQUESTS")
	if _, found := server.savedDevices(t, refusedEmail); found {
		t.Error("the refused email was put on the waiting list")
	}
}

func (server testServer) sendWaitlistRequestFromOrigin(method string, origin string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, waitlistPath, http.NoBody)
	request.RemoteAddr = randomClientAddress()
	request.Header.Set("Origin", origin)
	response := httptest.NewRecorder()
	server.router.ServeHTTP(response, request)
	return response
}

func (server testServer) joinWaitlist(t *testing.T, email string, devices ...string) *httptest.ResponseRecorder {
	t.Helper()

	t.Cleanup(func() {
		removeFromWaitlist(server.pool, server.emailProtector.Hash(email))
		server.pool.Exec(context.Background(), `DELETE FROM rate_limits WHERE limit_key = 'waitlist'`)
	})
	return server.send(http.MethodPost, waitlistPath, joinWaitlistRequest{Email: email, Devices: devices})
}

func (server testServer) savedDevices(t *testing.T, email string) ([]string, bool) {
	t.Helper()

	var devices []string
	err := server.pool.QueryRow(t.Context(), `SELECT devices FROM beta_waitlist WHERE email_hash = $1`, server.emailProtector.Hash(email)).Scan(&devices)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false
	}
	if err != nil {
		t.Fatalf("load waiting list row: %v", err)
	}
	return devices, true
}

func inviteTestEmail(t *testing.T, pool *pgxpool.Pool, emailProtector auth.EmailProtector, email string) {
	t.Helper()

	protectedEmail := emailProtector.Protect(email)
	t.Cleanup(func() { removeFromWaitlist(pool, protectedEmail.Hash) })
	err := store.NewWaitlistTable(pool).MarkInvited(t.Context(), protectedEmail)
	if err != nil {
		t.Fatalf("invite the test email: %v", err)
	}
}

func removeFromWaitlist(pool *pgxpool.Pool, emailHash string) {
	pool.Exec(context.Background(), `DELETE FROM beta_waitlist WHERE email_hash = $1`, emailHash)
}

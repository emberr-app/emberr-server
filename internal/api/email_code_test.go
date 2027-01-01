package api

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/emberr-app/emberr-server/internal/auth"
	"github.com/emberr-app/emberr-server/internal/store"
	"github.com/emberr-app/emberr-server/internal/testutil"
)

func TestEmailCodeAnswerIsTheSameForExistingAndUnknownEmails(t *testing.T) {
	pool := testutil.OpenTestDatabase(t)
	if err := store.ApplyMigrations(pool, "../../migrations"); err != nil {
		t.Fatal(err)
	}
	emailProtector := auth.NewEmailProtector([auth.EmailEncryptionKeyLength]byte{1}, [auth.EmailHashKeyLength]byte{2})
	mailSender := &testutil.FakeMailSender{}
	router := NewRouter(Services{
		Database:   pool,
		EmailCodes: auth.NewEmailCodes(pool, mailSender, emailProtector),
		RateLimits: store.NewRateLimitTable(pool),
	})

	existingEmail := "existing-" + strings.ToLower(rand.Text()) + "@example.com"
	unknownEmail := "unknown-" + strings.ToLower(rand.Text()) + "@example.com"
	encryptedEmail := emailProtector.Encrypt(existingEmail)
	var accountID int64
	err := pool.QueryRow(t.Context(),
		`INSERT INTO accounts (email_hash, encrypted_email, encrypted_email_nonce) VALUES ($1, $2, $3) RETURNING account_id`,
		emailProtector.Hash(existingEmail), encryptedEmail.Ciphertext, encryptedEmail.Nonce,
	).Scan(&accountID)
	if err != nil {
		t.Fatalf("insert account: %v", err)
	}
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM accounts WHERE account_id = $1`, accountID)
	})

	inviteTestEmail(t, pool, emailProtector, existingEmail)
	inviteTestEmail(t, pool, emailProtector, unknownEmail)
	remoteAddress := randomClientAddress()
	for _, purpose := range []string{"signup", "recover"} {
		existingEmailResponse := requestEmailCode(router, remoteAddress, existingEmail, purpose)
		unknownEmailResponse := requestEmailCode(router, remoteAddress, unknownEmail, purpose)

		if existingEmailResponse.Code != http.StatusOK {
			t.Errorf("%s for an existing email: status = %d, want %d", purpose, existingEmailResponse.Code, http.StatusOK)
		}
		if existingEmailResponse.Code != unknownEmailResponse.Code || existingEmailResponse.Body.String() != unknownEmailResponse.Body.String() {
			t.Errorf("%s answers differ: existing email got %d %q, unknown email got %d %q", purpose,
				existingEmailResponse.Code, existingEmailResponse.Body, unknownEmailResponse.Code, unknownEmailResponse.Body)
		}
	}

	var recipients []string
	for _, sentMail := range mailSender.SentMails() {
		recipients = append(recipients, sentMail.ToEmail)
	}
	if wantRecipients := []string{unknownEmail, existingEmail}; !slices.Equal(recipients, wantRecipients) {
		t.Fatalf("codes went to %v, want the signup code to the unknown email and the recovery code to the existing one: %v", recipients, wantRecipients)
	}
}

func TestWrongCodeAnswerIsTheSameForExistingAndUnknownEmails(t *testing.T) {
	server := newTestServer(t)
	account := server.signUp(t)
	unknownEmail := randomTestEmail()

	server.requestSignupCode(t, account.email)
	server.requestSignupCode(t, unknownEmail)
	existingSignupResponse := server.send(http.MethodPost, signupPath, newTestSignupRequest(account.email, "000000"))
	unknownSignupResponse := server.send(http.MethodPost, signupPath, newTestSignupRequest(unknownEmail, wrongCode(server.latestCode(t, unknownEmail))))
	requireSameWrongCodeAnswer(t, "signup", existingSignupResponse, unknownSignupResponse)

	server.requestRecoveryCode(t, account.email)
	server.requestRecoveryCode(t, unknownEmail)
	existingRecoverResponse := server.send(http.MethodPost, recoverPath, recoverRequest{
		Email: account.email, Code: wrongCode(server.latestCode(t, account.email)), DeviceName: testDeviceName,
	})
	unknownRecoverResponse := server.send(http.MethodPost, recoverPath, recoverRequest{Email: unknownEmail, Code: "000000", DeviceName: testDeviceName})
	requireSameWrongCodeAnswer(t, "recover", existingRecoverResponse, unknownRecoverResponse)
}

func TestServerWideCodeLimitGivesTheSameAnswerForExistingAndUnknownEmails(t *testing.T) {
	const requestsThatLimitEachAddress = 50
	const requestsThatBlockEveryAddress = 200
	server := newTestServer(t)

	account := server.signUp(t)
	repeatingAddress := randomClientAddress()
	firstEmail := randomTestEmail()
	inviteTestEmail(t, server.pool, server.emailProtector, firstEmail)
	firstResponse := requestEmailCode(server.router, repeatingAddress, firstEmail, "signup")
	if firstResponse.Code != http.StatusOK {
		t.Fatalf("first request from the repeating address: status = %d, want %d", firstResponse.Code, http.StatusOK)
	}
	countedRequests := 2
	server.requestCodesFromNewAddresses(t, requestsThatLimitEachAddress-countedRequests)

	existingEmailResponse := requestEmailCode(server.router, repeatingAddress, account.email, "recover")
	unknownEmailResponse := requestEmailCode(server.router, repeatingAddress, randomTestEmail(), "recover")
	requireSameAnswer(t, "repeating address in stage 1", existingEmailResponse, unknownEmailResponse, http.StatusTooManyRequests)

	existingEmailResponse = requestEmailCode(server.router, randomClientAddress(), account.email, "recover")
	unknownEmailResponse = requestEmailCode(server.router, randomClientAddress(), randomTestEmail(), "recover")
	requireSameAnswer(t, "new addresses in stage 1", existingEmailResponse, unknownEmailResponse, http.StatusOK)

	countedRequests = requestsThatLimitEachAddress + 2
	server.requestCodesFromNewAddresses(t, requestsThatBlockEveryAddress-1-countedRequests)
	existingEmailResponse = requestEmailCode(server.router, randomClientAddress(), account.email, "recover")
	unknownEmailResponse = requestEmailCode(server.router, randomClientAddress(), randomTestEmail(), "recover")
	requireSameAnswer(t, "new addresses in stage 2", existingEmailResponse, unknownEmailResponse, http.StatusTooManyRequests)
}

func (server testServer) requestCodesFromNewAddresses(t *testing.T, count int) {
	t.Helper()

	for range count {
		server.requestSignupCode(t, randomTestEmail())
	}
}

func requireSameAnswer(t *testing.T, situation string, existingEmailResponse *httptest.ResponseRecorder, unknownEmailResponse *httptest.ResponseRecorder, wantStatus int) {
	t.Helper()

	if existingEmailResponse.Code != wantStatus || unknownEmailResponse.Code != wantStatus {
		t.Fatalf("%s: existing email got %d, unknown email got %d, want %d", situation, existingEmailResponse.Code, unknownEmailResponse.Code, wantStatus)
	}
	if existingEmailResponse.Body.String() != unknownEmailResponse.Body.String() {
		t.Fatalf("%s: existing email got %q, unknown email got %q", situation, existingEmailResponse.Body, unknownEmailResponse.Body)
	}
}

func requireSameWrongCodeAnswer(t *testing.T, flow string, existingEmailResponse *httptest.ResponseRecorder, unknownEmailResponse *httptest.ResponseRecorder) {
	t.Helper()

	requireErrorCode(t, existingEmailResponse, http.StatusUnauthorized, "INCORRECT_CODE")
	if existingEmailResponse.Code != unknownEmailResponse.Code || existingEmailResponse.Body.String() != unknownEmailResponse.Body.String() {
		t.Errorf("%s wrong-code answers differ: existing email got %d %q, unknown email got %d %q", flow,
			existingEmailResponse.Code, existingEmailResponse.Body, unknownEmailResponse.Code, unknownEmailResponse.Body)
	}
}

func requestEmailCode(router http.Handler, remoteAddress string, email string, purpose string) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"email":%q,"purpose":%q}`, email, purpose)
	request := httptest.NewRequest(http.MethodPost, emailCodePath, strings.NewReader(body))
	request.RemoteAddr = remoteAddress
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

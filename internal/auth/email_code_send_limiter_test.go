package auth

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

var limiterTestStart = time.Date(2027, time.January, 1, 12, 0, 0, 0, time.UTC)

func TestEachAddressGetsOneCodePerWindowAfter50Requests(t *testing.T) {
	limiter := &emailCodeSendLimiter{}
	requestsFromOneAddress := 2
	acceptFromNewAddresses(t, limiter, requestsThatLimitEachAddress-requestsFromOneAddress, limiterTestStart)
	for range requestsFromOneAddress {
		if !limiter.countIfAllowed(testClientAddress, limiterTestStart) {
			t.Fatal("an address asking twice was refused before 50 requests")
		}
	}

	for range 2 * requestsThatBlockEveryAddress {
		if limiter.countIfAllowed(testClientAddress, limiterTestStart) {
			t.Fatal("an address that already asked was accepted after 50 requests")
		}
	}
	if !limiter.countIfAllowed("new address", limiterTestStart) {
		t.Fatal("a new address was refused, want refused requests left out of the total")
	}

	if limiter.countIfAllowed(testClientAddress, limiterTestStart.Add(codeRequestWindow-time.Second)) {
		t.Fatal("the address was accepted again before 5 minutes passed")
	}
	if !limiter.countIfAllowed(testClientAddress, limiterTestStart.Add(codeRequestWindow)) {
		t.Fatal("the address was still refused after 5 minutes")
	}
}

func TestEveryAddressIsRefusedFor10MinutesAt200Requests(t *testing.T) {
	limiter := &emailCodeSendLimiter{}
	acceptFromNewAddresses(t, limiter, requestsThatBlockEveryAddress-1, limiterTestStart)

	if limiter.countIfAllowed("address 200", limiterTestStart) {
		t.Fatal("request 200 was accepted")
	}
	if limiter.countIfAllowed("address 201", limiterTestStart.Add(everyAddressBlockDuration-time.Second)) {
		t.Fatal("a request inside the 10 minutes was accepted")
	}
	if !limiter.countIfAllowed("address 201", limiterTestStart.Add(everyAddressBlockDuration)) {
		t.Fatal("a request after the 10 minutes was refused")
	}
}

func TestLastStepRefusesRequestsThatPassedTheFirstCheckTogether(t *testing.T) {
	limiter := &emailCodeSendLimiter{}
	acceptFromNewAddresses(t, limiter, requestsThatLimitEachAddress, limiterTestStart)
	for range 2 {
		if limiter.wouldRefuse(testClientAddress, limiterTestStart) {
			t.Fatal("the first check refused an address that has not asked yet")
		}
	}

	if !limiter.countIfAllowed(testClientAddress, limiterTestStart) {
		t.Fatal("the first of the two requests was refused")
	}
	if limiter.countIfAllowed(testClientAddress, limiterTestStart) {
		t.Fatal("the second of the two requests was accepted")
	}
}

func TestRequestsRefusedByTheEmailLimitAreNotCountedServerWide(t *testing.T) {
	emailCodes, _ := newTestEmailCodes(t)
	email := newInvitedTestEmail(t, emailCodes)

	for range emailCodeSendLimit {
		if err := emailCodes.Send(t.Context(), email, EmailCodeForSignup, testClientAddress); err != nil {
			t.Fatal(err)
		}
	}
	if err := emailCodes.Send(t.Context(), email, EmailCodeForSignup, testClientAddress); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("send above the email's limit = %v, want %v", err, ErrTooManyAttempts)
	}
	if counted := len(emailCodes.sendLimiter.recentRequests); counted != emailCodeSendLimit {
		t.Fatalf("server-wide total = %d, want only the %d accepted requests", counted, emailCodeSendLimit)
	}
}

func TestRequestsRefusedServerWideDoNotUseUpTheEmailLimit(t *testing.T) {
	emailCodes, _ := newTestEmailCodes(t)
	now := time.Now()
	emailCodes.now = func() time.Time { return now }
	email := newInvitedTestEmail(t, emailCodes)
	if !emailCodes.sendLimiter.countIfAllowed(testClientAddress, now) {
		t.Fatal("the first request from the address was refused")
	}
	acceptFromNewAddresses(t, emailCodes.sendLimiter, requestsThatLimitEachAddress-1, now)

	for range emailCodeSendLimit {
		if err := emailCodes.Send(t.Context(), email, EmailCodeForSignup, testClientAddress); !errors.Is(err, ErrTooManyAttempts) {
			t.Fatalf("send from an address that already asked = %v, want %v", err, ErrTooManyAttempts)
		}
	}
	if err := emailCodes.Send(t.Context(), email, EmailCodeForSignup, "new address"); err != nil {
		t.Fatalf("send from a new address = %v, want the earlier refusals left out of the email's limit", err)
	}
}

func acceptFromNewAddresses(t *testing.T, limiter *emailCodeSendLimiter, count int, now time.Time) {
	t.Helper()

	for number := range count {
		if !limiter.countIfAllowed(fmt.Sprintf("filler address %d", number), now) {
			t.Fatalf("request %d from a new address was refused", number+1)
		}
	}
}
